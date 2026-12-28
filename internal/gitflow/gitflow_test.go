package gitflow

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheFranconianCoder/tachograph/internal/testutil"
)

type fixture struct {
	root    string
	main    string
	feature string
	remote  string
	engine  *Engine
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	root := t.TempDir()
	main := filepath.Join(root, "project")
	feature := filepath.Join(root, "project--feature")
	remote := filepath.Join(root, "remote.git")

	mustMkdir(t, main)
	git(t, main, "init", "-b", "main")
	git(t, main, "config", "user.name", "Test")
	git(t, main, "config", "user.email", "test@example.com")
	git(t, main, "config", "commit.gpgsign", "false")
	write(t, filepath.Join(main, "base.txt"), "base\n")
	git(t, main, "add", "-A")
	git(t, main, "commit", "-m", "base")
	git(t, main, "tag", "--no-sign", "v0.1.0")

	git(t, root, "init", "--bare", remote)
	git(t, main, "remote", "add", "origin", remote)
	git(t, main, "push", "-u", "origin", "main")
	git(t, main, "push", "origin", "v0.1.0")

	git(t, main, "worktree", "add", "-b", "feature", feature)
	write(t, filepath.Join(feature, "feature.txt"), "feature\n")
	git(t, feature, "add", "-A")
	git(t, feature, "commit", "-m", "add feature")
	git(t, feature, "push", "-u", "origin", "feature")

	write(t, filepath.Join(main, "main.txt"), "main\n")
	git(t, main, "add", "-A")
	git(t, main, "commit", "-m", "advance main")
	git(t, main, "fetch", "origin")

	return fixture{
		root:    root,
		main:    main,
		feature: feature,
		remote:  remote,
		engine:  NewEngine(Options{}),
	}
}

func TestInventory(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()

	inventory, err := fx.engine.Inventory(ctx, fx.feature)
	if err != nil {
		t.Fatalf("Inventory: %v", err)
	}
	if inventory.Project.MainWorktree != fx.main {
		t.Errorf("main worktree = %q, want %q", inventory.Project.MainWorktree, fx.main)
	}
	if inventory.Project.ID == "" || len(inventory.Project.ID) != 12 {
		t.Errorf("project id = %q, want 12 hex chars", inventory.Project.ID)
	}
	if got := ProjectID(inventory.Project.CommonDir); got != inventory.Project.ID {
		t.Errorf("ProjectID = %q, want %q", got, inventory.Project.ID)
	}
	if len(inventory.Remotes) != 1 || inventory.Remotes[0] != "origin" {
		t.Errorf("remotes = %v, want [origin]", inventory.Remotes)
	}
	if inventory.RemoteURLs["origin"] != fx.remote {
		t.Errorf("remote url = %q, want %q", inventory.RemoteURLs["origin"], fx.remote)
	}
	urls, err := fx.engine.RemoteURLs(ctx, fx.main)
	if err != nil {
		t.Fatalf("RemoteURLs: %v", err)
	}
	if urls["origin"] != fx.remote {
		t.Errorf("RemoteURLs origin = %q, want %q", urls["origin"], fx.remote)
	}

	if len(inventory.Branches) == 0 || !inventory.Branches[0].Main {
		t.Fatalf("branches = %+v, want the main branch first", inventory.Branches)
	}

	branches := map[string]Branch{}
	for _, branch := range inventory.Branches {
		branches[branch.Name] = branch
	}
	main, ok := branches["main"]
	if !ok || !main.Main || !main.Current || main.WorktreePath != fx.main {
		t.Errorf("main branch = %+v", main)
	}
	feature, ok := branches["feature"]
	if !ok || feature.Main || !feature.Current || feature.WorktreePath != fx.feature {
		t.Errorf("feature branch = %+v", feature)
	}
	if feature.Upstream != "origin/feature" {
		t.Errorf("feature upstream = %q", feature.Upstream)
	}
	if feature.MainAhead != 1 {
		t.Errorf("feature main ahead = %d, want 1", feature.MainAhead)
	}
	if main.MainAhead != 0 {
		t.Errorf("main main ahead = %d, want 0", main.MainAhead)
	}
	origin, ok := branches["origin/feature"]
	if !ok || !origin.Remote {
		t.Errorf("origin/feature = %+v, want a remote branch", origin)
	}
	if _, ok := branches["origin/HEAD"]; ok {
		t.Error("origin/HEAD must not be listed as a branch")
	}

	states := map[string]WorktreeState{}
	for _, state := range inventory.Worktrees {
		states[state.Path] = state
	}
	if states[fx.main].Branch != "main" || states[fx.feature].Branch != "feature" {
		t.Errorf("worktree states = %+v", inventory.Worktrees)
	}
	if states[fx.main].Dirty {
		t.Error("main worktree should be clean")
	}

	write(t, filepath.Join(fx.main, "dirty.txt"), "dirty\n")
	write(t, filepath.Join(fx.main, ".git", "SQUASH_MSG"), "pending\n")
	t.Cleanup(func() { _ = os.Remove(filepath.Join(fx.main, ".git", "SQUASH_MSG")) })
	inventory, err = fx.engine.Inventory(ctx, fx.main)
	if err != nil {
		t.Fatalf("Inventory dirty: %v", err)
	}
	for _, state := range inventory.Worktrees {
		if state.Path != fx.main {
			continue
		}
		if !state.Dirty || !state.Squash {
			t.Errorf("main state = %+v, want dirty and squash", state)
		}
		// An untracked file alone is dirty but not modified.
		if state.Modified {
			t.Errorf("main state = %+v, want modified false for an untracked-only worktree", state)
		}
	}

	// A change to a tracked file sets both flags.
	write(t, filepath.Join(fx.main, "base.txt"), "base changed\n")
	inventory, err = fx.engine.Inventory(ctx, fx.main)
	if err != nil {
		t.Fatalf("Inventory modified: %v", err)
	}
	for _, state := range inventory.Worktrees {
		if state.Path != fx.main {
			continue
		}
		if !state.Dirty || !state.Modified {
			t.Errorf("main state = %+v, want dirty and modified for a tracked change", state)
		}
	}
}

func TestGraph(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	git(t, fx.main, "merge", "--no-ff", "feature", "-m", "merge feature")

	graph, err := fx.engine.Graph(ctx, fx.main, 100, 0)
	if err != nil {
		t.Fatalf("Graph: %v", err)
	}
	if len(graph.Commits) < 4 {
		t.Fatalf("graph has %d commits, want at least 4", len(graph.Commits))
	}
	merge := graph.Commits[0]
	if len(merge.Parents) != 2 {
		t.Errorf("newest commit parents = %v, want a merge", merge.Parents)
	}
	if merge.Lane != 0 || len(merge.Occupied) == 0 {
		t.Errorf("merge lane = %d occupied = %v", merge.Lane, merge.Occupied)
	}
	if len(merge.ParentLanes) != 2 || merge.ParentLanes[0] != merge.Lane {
		t.Errorf("merge parent lanes = %v, lane = %d", merge.ParentLanes, merge.Lane)
	}

	refs := strings.Join(graph.Refs, " ")
	for _, want := range []string{"main", "feature", "origin/main", "origin/feature", "v0.1.0"} {
		if !strings.Contains(refs, want) {
			t.Errorf("refs %q do not contain %q", refs, want)
		}
	}
	if !strings.Contains(strings.Join(graph.Tags, " "), "v0.1.0") {
		t.Errorf("tags = %v, want v0.1.0", graph.Tags)
	}

	page, err := fx.engine.Graph(ctx, fx.main, 2, 0)
	if err != nil {
		t.Fatalf("Graph page: %v", err)
	}
	if len(page.Commits) != 2 || !page.HasMore {
		t.Errorf("page = %d commits, hasMore=%v", len(page.Commits), page.HasMore)
	}
	closed, err := fx.engine.Graph(ctx, fx.main, 100, 0)
	if err != nil {
		t.Fatalf("Graph closed: %v", err)
	}
	oldest := closed.Commits[len(closed.Commits)-1]
	if len(oldest.Parents) == 0 && len(oldest.Occupied) != 0 {
		t.Errorf("root commit %s leaves lanes %v hanging", oldest.Hash, oldest.Occupied)
	}
	next, err := fx.engine.Graph(ctx, fx.main, 2, 2)
	if err != nil {
		t.Fatalf("Graph next page: %v", err)
	}
	if len(next.Commits) == 0 || next.Commits[0].Hash == page.Commits[0].Hash {
		t.Error("second page does not advance")
	}
}

func TestCompare(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()

	compare, err := fx.engine.Compare(ctx, fx.main, "main", "feature", "feature", "")
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	if compare.Ahead != 1 || compare.Behind != 1 {
		t.Errorf("ahead/behind = %d/%d, want 1/1", compare.Ahead, compare.Behind)
	}
	if compare.MergeBase == "" || compare.Unrelated {
		t.Errorf("merge base = %q unrelated=%v", compare.MergeBase, compare.Unrelated)
	}
	if len(compare.Commits) != 1 || compare.Commits[0].Subject != "add feature" {
		t.Errorf("commits = %+v", compare.Commits)
	}
	if !containsFile(compare.Files, "feature.txt") {
		t.Errorf("files = %+v, want feature.txt", compare.Files)
	}
	if !strings.Contains(compare.Diff, "+feature") || compare.DiffTool == "" {
		t.Errorf("diff = %q tool=%q", compare.Diff, compare.DiffTool)
	}

	both, err := fx.engine.Compare(ctx, fx.main, "main", "feature", "both", "feature.txt")
	if err != nil {
		t.Fatalf("Compare both: %v", err)
	}
	if both.File != "feature.txt" || !strings.Contains(both.Diff, "+feature") {
		t.Errorf("filtered compare = %+v", both)
	}
	if _, err := fx.engine.Compare(ctx, fx.main, "main", "feature", "both", "nope.txt"); !errors.Is(err, ErrFileNotInCompare) {
		t.Errorf("filter error = %v, want ErrFileNotInCompare", err)
	}
	if _, err := fx.engine.Compare(ctx, fx.main, "main", "feature", "sideways", ""); err == nil {
		t.Error("invalid mode was accepted")
	}
}

func TestCompareWorktree(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	mustMkdir(t, repo)
	git(t, repo, "init", "-b", "main")
	git(t, repo, "config", "user.name", "Test")
	git(t, repo, "config", "user.email", "test@example.com")
	write(t, filepath.Join(repo, "base.txt"), "base\n")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-m", "base")
	git(t, repo, "checkout", "-b", "feature")
	write(t, filepath.Join(repo, "feature.txt"), "feature\n")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-m", "feature work")
	write(t, filepath.Join(repo, "base.txt"), "working tree\n")

	compare, err := NewEngine(Options{}).Compare(t.Context(), repo, "main", "@WORKTREE", "feature", "")
	if err != nil {
		t.Fatalf("Compare(@WORKTREE): %v", err)
	}
	if !compare.Worktree || compare.Head.Name != "@WORKTREE" {
		t.Errorf("compare head = %+v, worktree=%v", compare.Head, compare.Worktree)
	}
	if !containsFile(compare.Files, "feature.txt") || !containsFile(compare.Files, "base.txt") {
		t.Errorf("files = %+v, want the branch commit and the working-tree change", compare.Files)
	}
	if !strings.Contains(compare.Diff, "+feature") || !strings.Contains(compare.Diff, "+working tree") {
		t.Errorf("diff does not include both sides:\n%s", compare.Diff)
	}
	if compare.Ahead != 1 {
		t.Errorf("ahead = %d, want 1 committed feature commit", compare.Ahead)
	}
}

func TestCompareUnrelatedHistories(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()

	git(t, fx.main, "checkout", "--orphan", "lonely")
	git(t, fx.main, "rm", "-rf", "--cached", ".")
	write(t, filepath.Join(fx.main, "lonely.txt"), "lonely\n")
	git(t, fx.main, "add", "-A")
	git(t, fx.main, "commit", "-m", "lonely root")
	git(t, fx.main, "checkout", "main")

	compare, err := fx.engine.Compare(ctx, fx.main, "main", "lonely", "feature", "")
	if err != nil {
		t.Fatalf("Compare unrelated: %v", err)
	}
	if !compare.Unrelated {
		t.Error("unrelated histories were not reported")
	}
	if compare.Diff == "" {
		t.Error("unrelated comparison has no diff")
	}
}

func TestCommitDetail(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()

	output := git(t, fx.feature, "rev-parse", "HEAD")
	detail, err := fx.engine.CommitDetail(ctx, fx.main, strings.TrimSpace(output), nil)
	if err != nil {
		t.Fatalf("CommitDetail: %v", err)
	}
	if detail.Subject != "add feature" || detail.Parent == "" {
		t.Errorf("detail = %+v", detail)
	}
	if !containsFile(detail.Files, "feature.txt") || !strings.Contains(detail.Diff, "+feature") {
		t.Errorf("detail files/diff = %+v %q", detail.Files, detail.Diff)
	}

	filtered, err := fx.engine.CommitDetail(ctx, fx.main, detail.Hash, []string{"feature.txt"})
	if err != nil {
		t.Fatalf("CommitDetail filtered: %v", err)
	}
	if filtered.File != "feature.txt" {
		t.Errorf("file = %q", filtered.File)
	}
	if _, err := fx.engine.CommitDetail(ctx, fx.main, detail.Hash, []string{"main.txt"}); !errors.Is(err, ErrFileNotInCommit) {
		t.Errorf("filter error = %v, want ErrFileNotInCommit", err)
	}
	if _, err := fx.engine.CommitDetail(ctx, fx.main, "deadbeef", nil); !errors.Is(err, ErrUnknownRef) {
		t.Errorf("unknown hash error = %v, want ErrUnknownRef", err)
	}
}

func TestCommitDetailBody(t *testing.T) {
	fx := newFixture(t)
	git(t, fx.main, "commit", "--allow-empty", "-m", "subject line", "-m", "first body line\n\nsecond body line")
	head := strings.TrimSpace(git(t, fx.main, "rev-parse", "HEAD"))

	detail, err := fx.engine.CommitDetail(t.Context(), fx.main, head, nil)
	if err != nil {
		t.Fatalf("CommitDetail: %v", err)
	}
	if detail.Subject != "subject line" {
		t.Errorf("subject = %q", detail.Subject)
	}
	if want := "first body line\n\nsecond body line"; detail.Body != want {
		t.Errorf("body = %q, want %q", detail.Body, want)
	}
}

func TestCommitDetailRename(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()

	write(t, filepath.Join(fx.feature, "renamed.txt"), "renamed\n")
	git(t, fx.feature, "add", "-A")
	git(t, fx.feature, "mv", "feature.txt", "moved.txt")
	git(t, fx.feature, "commit", "-m", "rename feature")
	head := strings.TrimSpace(git(t, fx.feature, "rev-parse", "HEAD"))

	detail, err := fx.engine.CommitDetail(ctx, fx.feature, head, nil)
	if err != nil {
		t.Fatalf("CommitDetail: %v", err)
	}
	var renamed *File
	for index := range detail.Files {
		if detail.Files[index].Path == "moved.txt" {
			renamed = &detail.Files[index]
		}
	}
	if renamed == nil || renamed.Status != "R" || renamed.OldPath != "feature.txt" {
		t.Errorf("files = %+v, want a rename feature.txt -> moved.txt", detail.Files)
	}
}

func TestGraphEmptyRepository(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "empty")
	mustMkdir(t, repo)
	git(t, repo, "init", "-b", "main")

	graph, err := NewEngine(Options{}).Graph(t.Context(), repo, 10, 0)
	if err != nil {
		t.Fatalf("Graph(empty): %v", err)
	}
	if len(graph.Commits) != 0 || graph.HasMore {
		t.Errorf("empty graph = %+v", graph)
	}
}

func TestGraphDetachedHeadWithoutRefs(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "detached")
	mustMkdir(t, repo)
	git(t, repo, "init", "-b", "main")
	git(t, repo, "config", "user.name", "Test")
	git(t, repo, "config", "user.email", "test@example.com")
	write(t, filepath.Join(repo, "a.txt"), "a\n")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-m", "only commit")
	git(t, repo, "checkout", "--detach")
	git(t, repo, "branch", "-D", "main")

	graph, err := NewEngine(Options{}).Graph(t.Context(), repo, 10, 0)
	if err != nil {
		t.Fatalf("Graph(detached): %v", err)
	}
	if len(graph.Commits) != 1 || len(graph.Refs) != 0 {
		t.Errorf("detached graph = %d commits, refs %v", len(graph.Commits), graph.Refs)
	}
}

func TestSignedCommit(t *testing.T) {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen is required for the signature fixture")
	}
	root := t.TempDir()
	repo := filepath.Join(root, "signed")
	mustMkdir(t, repo)
	git(t, repo, "init", "-b", "main")
	git(t, repo, "config", "user.name", "Test")
	git(t, repo, "config", "user.email", "me@example.com")
	git(t, repo, "config", "commit.gpgsign", "false")
	// Reproduce the user's setup: Git would print the verification text before
	// every machine-readable format unless the engine suppresses it.
	git(t, repo, "config", "log.showSignature", "true")
	write(t, filepath.Join(repo, "base.txt"), "base\n")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-m", "base")

	key := filepath.Join(root, "signing-key")
	command := exec.CommandContext(t.Context(), "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, output)
	}
	publicKey, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	allowed := filepath.Join(root, "allowed_signers")
	if err := os.WriteFile(allowed, []byte("me@example.com "+strings.TrimSpace(string(publicKey))+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "config", "gpg.format", "ssh")
	git(t, repo, "config", "user.signingkey", key+".pub")
	git(t, repo, "config", "gpg.ssh.allowedSignersFile", allowed)
	git(t, repo, "config", "commit.gpgsign", "true")
	write(t, filepath.Join(repo, "signed.txt"), "signed\n")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-S", "-m", "signed change")
	head := strings.TrimSpace(git(t, repo, "rev-parse", "HEAD"))

	engine := NewEngine(Options{})
	graph, err := engine.Graph(t.Context(), repo, 10, 0)
	if err != nil {
		t.Fatalf("Graph: %v", err)
	}
	if len(graph.Commits) < 2 {
		t.Fatalf("graph commits = %d", len(graph.Commits))
	}
	newest := graph.Commits[0]
	if newest.Hash != head || len(newest.Hash) != 40 {
		t.Errorf("hash = %q, want the clean 40-char hash %q", newest.Hash, head)
	}
	if newest.Signature != "G" || newest.Signer != "me@example.com" {
		t.Errorf("graph signature = %q signer = %q", newest.Signature, newest.Signer)
	}
	oldest := graph.Commits[len(graph.Commits)-1]
	if oldest.Signature != "" || oldest.Signer != "" {
		t.Errorf("unsigned commit reported signature %q signer %q", oldest.Signature, oldest.Signer)
	}

	detail, err := engine.CommitDetail(t.Context(), repo, head, nil)
	if err != nil {
		t.Fatalf("CommitDetail: %v", err)
	}
	if detail.Hash != head || detail.Subject != "signed change" {
		t.Errorf("detail hash/subject = %q %q", detail.Hash, detail.Subject)
	}
	if detail.Signature != "G" || detail.Signer != "me@example.com" || !strings.HasPrefix(detail.SignatureKey, "SHA256:") {
		t.Errorf("detail signature = %q signer = %q key = %q", detail.Signature, detail.Signer, detail.SignatureKey)
	}
	if !containsFile(detail.Files, "signed.txt") {
		t.Errorf("detail files = %+v", detail.Files)
	}

	parent := strings.TrimSpace(git(t, repo, "rev-parse", "HEAD~1"))
	compare, err := engine.Compare(t.Context(), repo, parent, head, "feature", "")
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	if len(compare.Commits) != 1 || compare.Commits[0].Signature != "G" {
		t.Errorf("compare commits = %+v", compare.Commits)
	}

	// Without allowed signers, Git reports N for a signed SSH commit. The
	// engine must still mark it as signed (E), never as unsigned.
	git(t, repo, "config", "--unset", "gpg.ssh.allowedSignersFile")
	graph, err = engine.Graph(t.Context(), repo, 10, 0)
	if err != nil {
		t.Fatalf("Graph(unverified): %v", err)
	}
	if graph.Commits[0].Signature != "E" {
		t.Errorf("unverified graph signature = %q, want E", graph.Commits[0].Signature)
	}
	detail, err = engine.CommitDetail(t.Context(), repo, head, nil)
	if err != nil {
		t.Fatalf("CommitDetail(unverified): %v", err)
	}
	if detail.Signature != "E" {
		t.Errorf("unverified detail signature = %q, want E", detail.Signature)
	}

	compare, err = engine.Compare(t.Context(), repo, parent, head, "feature", "")
	if err != nil {
		t.Fatalf("Compare(unverified): %v", err)
	}
	if len(compare.Commits) != 1 || compare.Commits[0].Signature != "E" {
		t.Errorf("unverified compare commits = %+v", compare.Commits)
	}
}

func TestRefValidation(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()

	for _, ref := range []string{"-main", "main~1", "main^{commit}", "main..feature", "ma in", "main\ttab"} {
		if _, err := fx.engine.Compare(ctx, fx.main, ref, "feature", "feature", ""); !errors.Is(err, ErrUnknownRef) {
			t.Errorf("Compare(%q) error = %v, want ErrUnknownRef", ref, err)
		}
	}
	if _, err := fx.engine.Inventory(ctx, filepath.Join(fx.root, "missing")); !errors.Is(err, ErrUnknownRepository) {
		t.Errorf("Inventory(missing) error = %v, want ErrUnknownRepository", err)
	}
	if _, err := fx.engine.Graph(ctx, filepath.Join(fx.root, "missing"), 10, 0); !errors.Is(err, ErrUnknownRepository) {
		t.Errorf("Graph(missing) error = %v, want ErrUnknownRepository", err)
	}
}

func containsFile(files []File, path string) bool {
	for _, file := range files {
		if file.Path == path {
			return true
		}
	}

	return false
}

func mustMkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	command := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir}, args...)...)
	command.Env = append(os.Environ(), testutil.GitEnv()...)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}

	return string(output)
}
