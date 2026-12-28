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

func TestChanges(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()

	write(t, filepath.Join(fx.feature, "staged.txt"), "staged\n")
	git(t, fx.feature, "add", "staged.txt")
	write(t, filepath.Join(fx.feature, "feature.txt"), "feature changed\n")
	write(t, filepath.Join(fx.feature, "untracked.txt"), "untracked\n")

	changes, err := fx.engine.Changes(ctx, fx.feature)
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	staged := changeByPath(t, changes, "staged.txt")
	if !staged.Staged || staged.Unstaged || staged.Status != "A" {
		t.Errorf("staged.txt = %+v", staged)
	}
	modified := changeByPath(t, changes, "feature.txt")
	if modified.Staged || !modified.Unstaged || modified.Status != "M" {
		t.Errorf("feature.txt = %+v", modified)
	}
	untracked := changeByPath(t, changes, "untracked.txt")
	if !untracked.Untracked || !untracked.Unstaged || untracked.Status != "?" {
		t.Errorf("untracked.txt = %+v", untracked)
	}
}

func TestChangesRename(t *testing.T) {
	fx := newFixture(t)
	git(t, fx.feature, "mv", "feature.txt", "renamed.txt")

	changes, err := fx.engine.Changes(t.Context(), fx.feature)
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	renamed := changeByPath(t, changes, "renamed.txt")
	if renamed.Status != "R" || renamed.OldPath != "feature.txt" || !renamed.Staged {
		t.Errorf("renamed.txt = %+v", renamed)
	}
}

func TestDiff(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()

	write(t, filepath.Join(fx.feature, "feature.txt"), "feature changed\n")
	diff, err := fx.engine.Diff(ctx, fx.feature, "feature.txt", false)
	if err != nil {
		t.Fatalf("Diff(unstaged): %v", err)
	}
	if !strings.Contains(diff.Patch, "+feature changed") || diff.DiffTool == "" {
		t.Errorf("unstaged diff = %q tool=%q", diff.Patch, diff.DiffTool)
	}

	git(t, fx.feature, "add", "feature.txt")
	staged, err := fx.engine.Diff(ctx, fx.feature, "feature.txt", true)
	if err != nil {
		t.Fatalf("Diff(staged): %v", err)
	}
	if !strings.Contains(staged.Patch, "+feature changed") {
		t.Errorf("staged diff = %q", staged.Patch)
	}

	write(t, filepath.Join(fx.feature, "untracked.txt"), "untracked line\n")
	untracked, err := fx.engine.Diff(ctx, fx.feature, "untracked.txt", false)
	if err != nil {
		t.Fatalf("Diff(untracked): %v", err)
	}
	if !strings.Contains(untracked.Patch, "+untracked line") {
		t.Errorf("untracked diff = %q", untracked.Patch)
	}
}

func TestStageAndUnstage(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()

	write(t, filepath.Join(fx.feature, "a.txt"), "a\n")
	write(t, filepath.Join(fx.feature, "b.txt"), "b\n")

	if _, err := fx.engine.Stage(ctx, fx.feature, []string{"a.txt"}, false); err != nil {
		t.Fatalf("Stage(a): %v", err)
	}
	changes, err := fx.engine.Changes(ctx, fx.feature)
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	if !changeByPath(t, changes, "a.txt").Staged || changeByPath(t, changes, "b.txt").Staged {
		t.Errorf("changes after Stage(a) = %+v", changes)
	}

	if _, err := fx.engine.Unstage(ctx, fx.feature, []string{"a.txt"}, false); err != nil {
		t.Fatalf("Unstage(a): %v", err)
	}
	if _, err := fx.engine.Stage(ctx, fx.feature, nil, true); err != nil {
		t.Fatalf("Stage(all): %v", err)
	}
	changes, err = fx.engine.Changes(ctx, fx.feature)
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	if !changeByPath(t, changes, "a.txt").Staged || !changeByPath(t, changes, "b.txt").Staged {
		t.Errorf("changes after Stage(all) = %+v", changes)
	}

	if _, err := fx.engine.Unstage(ctx, fx.feature, nil, true); err != nil {
		t.Fatalf("Unstage(all): %v", err)
	}
	changes, err = fx.engine.Changes(ctx, fx.feature)
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	for _, change := range changes {
		if change.Staged {
			t.Errorf("%s is still staged after Unstage(all)", change.Path)
		}
	}
	if _, err := fx.engine.Unstage(ctx, fx.feature, nil, true); !errors.Is(err, ErrNothingToStage) {
		t.Errorf("Unstage(all) with nothing staged = %v, want ErrNothingToStage", err)
	}

	if _, err := fx.engine.Stage(ctx, fx.feature, []string{"../escape"}, false); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("invalid stage path error = %v, want ErrInvalidInput", err)
	}
	if _, err := fx.engine.Stage(ctx, fx.feature, []string{"nope.txt"}, false); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("unknown stage path error = %v, want ErrInvalidInput", err)
	}
}

func TestStageAllStagesWorktreeChanges(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()

	git(t, fx.feature, "mv", "feature.txt", "renamed.txt")
	if err := os.Remove(filepath.Join(fx.feature, "base.txt")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(fx.feature, ".gitignore"), "ignored.txt\n")
	write(t, filepath.Join(fx.feature, "ignored.txt"), "ignored\n")
	write(t, filepath.Join(fx.feature, "untracked.txt"), "untracked\n")

	if _, err := fx.engine.Stage(ctx, fx.feature, nil, true); err != nil {
		t.Fatalf("Stage(all): %v", err)
	}
	changes, err := fx.engine.Changes(ctx, fx.feature)
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	for _, path := range []string{".gitignore", "base.txt", "renamed.txt", "untracked.txt"} {
		if !changeByPath(t, changes, path).Staged {
			t.Errorf("%s is not staged after Stage(all)", path)
		}
	}
	for _, change := range changes {
		if change.Path == "ignored.txt" {
			t.Errorf("ignored.txt entered the change list after Stage(all): %+v", change)
		}
	}
	if _, err := fx.engine.Stage(ctx, fx.feature, nil, true); !errors.Is(err, ErrNothingToStage) {
		t.Errorf("Stage(all) with nothing unstaged = %v, want ErrNothingToStage", err)
	}
}

func TestUnstageWithoutHead(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "empty")
	mustMkdir(t, repo)
	git(t, repo, "init", "-b", "main")
	git(t, repo, "config", "user.name", "Test")
	git(t, repo, "config", "user.email", "test@example.com")
	write(t, filepath.Join(repo, "first.txt"), "first\n")

	engine := NewEngine(Options{})
	if _, err := engine.Stage(t.Context(), repo, nil, true); err != nil {
		t.Fatalf("Stage: %v", err)
	}
	if _, err := engine.Unstage(t.Context(), repo, nil, true); err != nil {
		t.Fatalf("Unstage: %v", err)
	}
	changes, err := engine.Changes(t.Context(), repo)
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	for _, change := range changes {
		if change.Staged {
			t.Errorf("%s is still staged", change.Path)
		}
	}
	if _, err := engine.Unstage(t.Context(), repo, nil, true); !errors.Is(err, ErrNothingToStage) {
		t.Errorf("Unstage(all) with nothing staged = %v, want ErrNothingToStage", err)
	}
}

func TestCommit(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()

	write(t, filepath.Join(fx.feature, "one.txt"), "one\n")
	write(t, filepath.Join(fx.feature, "two.txt"), "two\n")
	git(t, fx.feature, "add", "one.txt")

	if _, err := fx.engine.Commit(ctx, fx.feature, "   "); !errors.Is(err, ErrEmptyMessage) {
		t.Errorf("empty message error = %v, want ErrEmptyMessage", err)
	}
	result, err := fx.engine.Commit(ctx, fx.feature, "add one file")
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if result.Commit == "" || !strings.HasPrefix(result.Commit, strings.TrimSpace(git(t, fx.feature, "rev-parse", "HEAD"))) {
		t.Errorf("commit = %+v", result)
	}
	if subject := strings.TrimSpace(git(t, fx.feature, "log", "-1", "--format=%s")); subject != "add one file" {
		t.Errorf("subject = %q", subject)
	}
	files := git(t, fx.feature, "show", "--format=", "--name-only", "HEAD")
	if !strings.Contains(files, "one.txt") || strings.Contains(files, "two.txt") {
		t.Errorf("committed files = %q, want only one.txt", files)
	}

	if _, err := fx.engine.Commit(ctx, fx.feature, "nothing staged"); !errors.Is(err, ErrNoStagedChanges) {
		t.Errorf("empty stage error = %v, want ErrNoStagedChanges", err)
	}
}

func TestCommitHookFailureKeepsStage(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	gitDir := strings.TrimSpace(git(t, fx.feature, "rev-parse", "--path-format=absolute", "--git-common-dir"))
	hook := filepath.Join(gitDir, "hooks", "pre-commit")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\necho 'hook stdout marker'\necho 'hook stderr marker' >&2\nexit 1\n"
	if err := os.WriteFile(hook, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(hook) })

	write(t, filepath.Join(fx.feature, "blocked.txt"), "blocked\n")
	git(t, fx.feature, "add", "blocked.txt")
	result, err := fx.engine.Commit(ctx, fx.feature, "blocked by hook")
	if err == nil {
		t.Fatal("commit succeeded despite a failing pre-commit hook")
	}
	if !strings.Contains(result.Output, "hook stdout marker") {
		t.Errorf("result output = %q, want the hook's stdout", result.Output)
	}
	changes, err := fx.engine.Changes(ctx, fx.feature)
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	if !changeByPath(t, changes, "blocked.txt").Staged {
		t.Error("staged set was lost after the hook failure")
	}
}

func TestCommitDetachedHead(t *testing.T) {
	fx := newFixture(t)
	write(t, filepath.Join(fx.feature, "detached.txt"), "detached\n")
	git(t, fx.feature, "add", "detached.txt")
	git(t, fx.feature, "checkout", "--detach")

	if _, err := fx.engine.Commit(t.Context(), fx.feature, "detached commit"); !errors.Is(err, ErrDetachedHead) {
		t.Errorf("detached commit error = %v, want ErrDetachedHead", err)
	}
}

func TestCommitRejectsPendingSquash(t *testing.T) {
	fx := newFixture(t)
	gitDir := strings.TrimSpace(git(t, fx.feature, "rev-parse", "--absolute-git-dir"))
	marker := filepath.Join(gitDir, "SQUASH_MSG")
	if err := os.WriteFile(marker, []byte("pending\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(marker) })

	write(t, filepath.Join(fx.feature, "pending.txt"), "pending\n")
	git(t, fx.feature, "add", "pending.txt")
	if _, err := fx.engine.Commit(t.Context(), fx.feature, "pending"); !errors.Is(err, ErrOperationPending) {
		t.Errorf("commit error = %v, want ErrOperationPending", err)
	}
	if _, err := fx.engine.Stage(t.Context(), fx.feature, nil, true); !errors.Is(err, ErrOperationPending) {
		t.Errorf("stage error = %v, want ErrOperationPending", err)
	}
}

func TestCommitRejectsConflicts(t *testing.T) {
	fx := newFixture(t)
	git(t, fx.main, "checkout", "-b", "conflict")
	write(t, filepath.Join(fx.main, "base.txt"), "conflict\n")
	git(t, fx.main, "commit", "-am", "conflict change")
	git(t, fx.main, "checkout", "main")
	write(t, filepath.Join(fx.main, "base.txt"), "main\n")
	git(t, fx.main, "commit", "-am", "main change")
	gitExpectFailure(t, fx.main, "merge", "conflict")

	changes, err := fx.engine.Changes(t.Context(), fx.main)
	if err != nil {
		t.Fatalf("Changes: %v", err)
	}
	conflicted := changeByPath(t, changes, "base.txt")
	if conflicted.Status != "U" {
		t.Errorf("base.txt = %+v, want U", conflicted)
	}
	if _, err := fx.engine.Commit(t.Context(), fx.main, "resolve"); !errors.Is(err, ErrConflicts) {
		t.Errorf("commit error = %v, want ErrConflicts", err)
	}
	if _, err := fx.engine.Stage(t.Context(), fx.main, nil, true); !errors.Is(err, ErrConflicts) {
		t.Errorf("stage error = %v, want ErrConflicts", err)
	}
}

func changeByPath(t *testing.T, changes []ChangeFile, path string) ChangeFile {
	t.Helper()
	for _, change := range changes {
		if change.Path == path {
			return change
		}
	}
	t.Fatalf("change %q not found in %+v", path, changes)

	return ChangeFile{}
}

func gitExpectFailure(t *testing.T, dir string, args ...string) string {
	t.Helper()
	command := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir}, args...)...)
	command.Env = append(os.Environ(), testutil.GitEnv()...)
	output, err := command.CombinedOutput()
	if err == nil {
		t.Fatalf("git %s succeeded, want a failure", strings.Join(args, " "))
	}

	return string(output)
}
