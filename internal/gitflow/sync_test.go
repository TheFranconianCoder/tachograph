package gitflow

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFetchUpdatesAndPrunesRefs(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	git(t, fx.main, "push", "origin", "main")

	clone := cloneRemote(t, fx)
	write(t, filepath.Join(clone, "remote.txt"), "remote\n")
	git(t, clone, "add", "-A")
	git(t, clone, "commit", "-m", "advance remote")
	git(t, clone, "push", "origin", "main")
	remoteHead := strings.TrimSpace(git(t, clone, "rev-parse", "HEAD"))

	head := strings.TrimSpace(git(t, fx.main, "rev-parse", "HEAD"))
	git(t, fx.main, "update-ref", "refs/remotes/origin/stale", head)

	result, err := fx.engine.Fetch(ctx, fx.main, true)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(result.RemovedRefs) != 1 || result.RemovedRefs[0] != "origin/stale" {
		t.Errorf("removed refs = %v, want [origin/stale]", result.RemovedRefs)
	}
	if got := strings.TrimSpace(git(t, fx.main, "rev-parse", "origin/main")); got != remoteHead {
		t.Errorf("origin/main = %s, want %s", got, remoteHead)
	}
	if !strings.Contains(result.Output, "fetched 1 remote") {
		t.Errorf("output = %q", result.Output)
	}

	if _, err := fx.engine.Fetch(ctx, fx.main, false); err != nil {
		t.Fatalf("Fetch(no prune): %v", err)
	}
}

func TestPullFastForward(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	git(t, fx.main, "push", "origin", "main")

	clone := cloneRemote(t, fx)
	write(t, filepath.Join(clone, "remote.txt"), "remote\n")
	git(t, clone, "add", "-A")
	git(t, clone, "commit", "-m", "advance remote")
	git(t, clone, "push", "origin", "main")
	remoteHead := strings.TrimSpace(git(t, clone, "rev-parse", "HEAD"))

	result, err := fx.engine.Pull(ctx, fx.main, "")
	if err != nil {
		t.Fatalf("Pull: %v", err)
	}
	if result.State != "fast-forward" || result.Commit != remoteHead {
		t.Errorf("pull result = %+v, want a fast-forward to %s", result, remoteHead)
	}
	if head := strings.TrimSpace(git(t, fx.main, "rev-parse", "HEAD")); head != remoteHead {
		t.Errorf("HEAD = %s, want %s", head, remoteHead)
	}
	if result.Branch != "main" || result.Upstream != "origin/main" {
		t.Errorf("branch context = %q -> %q", result.Branch, result.Upstream)
	}
}

func TestPullAllowsUntrackedFiles(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	git(t, fx.main, "push", "origin", "main")

	clone := cloneRemote(t, fx)
	write(t, filepath.Join(clone, "remote.txt"), "remote\n")
	git(t, clone, "add", "-A")
	git(t, clone, "commit", "-m", "advance remote")
	git(t, clone, "push", "origin", "main")
	remoteHead := strings.TrimSpace(git(t, clone, "rev-parse", "HEAD"))

	// An untracked file must not block the fast-forward, and it must survive.
	untracked := filepath.Join(fx.main, "scratch.txt")
	write(t, untracked, "scratch\n")

	result, err := fx.engine.Pull(ctx, fx.main, "")
	if err != nil {
		t.Fatalf("Pull with untracked file: %v", err)
	}
	if result.State != "fast-forward" || result.Commit != remoteHead {
		t.Errorf("pull result = %+v, want a fast-forward to %s", result, remoteHead)
	}
	if head := strings.TrimSpace(git(t, fx.main, "rev-parse", "HEAD")); head != remoteHead {
		t.Errorf("HEAD = %s, want %s", head, remoteHead)
	}
	if _, err := os.Stat(untracked); err != nil {
		t.Errorf("untracked file disappeared after pull: %v", err)
	}
}

func TestPullUpToDate(t *testing.T) {
	fx := newFixture(t)
	git(t, fx.main, "push", "origin", "main")

	result, err := fx.engine.Pull(t.Context(), fx.main, "ff-only")
	if err != nil {
		t.Fatalf("Pull: %v", err)
	}
	if result.State != "up-to-date" || result.Ahead != 0 || result.Behind != 0 {
		t.Errorf("pull result = %+v, want up-to-date", result)
	}
}

func TestPullDiverged(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	git(t, fx.main, "push", "origin", "main")

	clone := cloneRemote(t, fx)
	write(t, filepath.Join(clone, "remote.txt"), "remote\n")
	git(t, clone, "add", "-A")
	git(t, clone, "commit", "-m", "advance remote")
	git(t, clone, "push", "origin", "main")

	write(t, filepath.Join(fx.main, "local.txt"), "local\n")
	git(t, fx.main, "add", "-A")
	git(t, fx.main, "commit", "-m", "advance local")
	before := strings.TrimSpace(git(t, fx.main, "rev-parse", "HEAD"))

	result, err := fx.engine.Pull(ctx, fx.main, "")
	if !errors.Is(err, ErrDiverged) {
		t.Fatalf("Pull error = %v, want ErrDiverged", err)
	}
	if result.State != "diverged" || result.Ahead != 1 || result.Behind != 1 {
		t.Errorf("pull result = %+v, want 1 ahead and 1 behind", result)
	}
	if after := strings.TrimSpace(git(t, fx.main, "rev-parse", "HEAD")); after != before {
		t.Errorf("HEAD moved from %s to %s", before, after)
	}
}

func TestPullDirtyAndNoUpstream(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	write(t, filepath.Join(fx.main, "base.txt"), "changed\n")
	if _, err := fx.engine.Pull(ctx, fx.main, ""); !errors.Is(err, ErrWorktreeDirty) {
		t.Errorf("dirty pull error = %v, want ErrWorktreeDirty", err)
	}
	git(t, fx.main, "checkout", "--", "base.txt")

	git(t, fx.main, "checkout", "-b", "lonely")
	if _, err := fx.engine.Pull(ctx, fx.main, ""); !errors.Is(err, ErrNoUpstream) {
		t.Errorf("no upstream pull error = %v, want ErrNoUpstream", err)
	}
	if _, err := fx.engine.Pull(ctx, fx.main, "merge"); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("merge strategy error = %v, want ErrInvalidInput", err)
	}
}

func TestPushPublishesAndUpdates(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	linked := filepath.Join(fx.root, "project--publish")
	git(t, fx.main, "worktree", "add", "-b", "publish", linked)
	write(t, filepath.Join(linked, "publish.txt"), "publish\n")
	git(t, linked, "add", "-A")
	git(t, linked, "commit", "-m", "publish work")

	result, err := fx.engine.Push(ctx, linked, true, "")
	if err != nil {
		t.Fatalf("Push(publish): %v", err)
	}
	if result.Upstream != "origin/publish" {
		t.Errorf("upstream = %q, want origin/publish", result.Upstream)
	}
	if got := strings.TrimSpace(git(t, fx.remote, "rev-parse", "publish")); got != result.Commit {
		t.Errorf("remote publish = %s, want %s", got, result.Commit)
	}

	write(t, filepath.Join(linked, "publish.txt"), "publish two\n")
	git(t, linked, "add", "-A")
	git(t, linked, "commit", "-m", "publish again")
	result, err = fx.engine.Push(ctx, linked, false, "")
	if err != nil {
		t.Fatalf("Push: %v", err)
	}
	if got := strings.TrimSpace(git(t, fx.remote, "rev-parse", "publish")); got != result.Commit {
		t.Errorf("remote publish = %s, want %s", got, result.Commit)
	}
}

func TestPushRejectedNonFastForward(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	git(t, fx.main, "push", "origin", "main")

	clone := cloneRemote(t, fx)
	write(t, filepath.Join(clone, "remote.txt"), "remote\n")
	git(t, clone, "add", "-A")
	git(t, clone, "commit", "-m", "advance remote")
	git(t, clone, "push", "origin", "main")

	write(t, filepath.Join(fx.main, "local.txt"), "local\n")
	git(t, fx.main, "add", "-A")
	git(t, fx.main, "commit", "-m", "advance local")
	before := strings.TrimSpace(git(t, fx.main, "rev-parse", "HEAD"))

	_, err := fx.engine.Push(ctx, fx.main, false, "")
	if !errors.Is(err, ErrPushRejected) {
		t.Fatalf("Push error = %v, want ErrPushRejected", err)
	}
	if after := strings.TrimSpace(git(t, fx.main, "rev-parse", "HEAD")); after != before {
		t.Errorf("HEAD moved from %s to %s", before, after)
	}
	if pushed := strings.TrimSpace(git(t, fx.remote, "rev-parse", "main")); pushed == before {
		t.Error("the rejected commit reached the remote")
	}
}

func TestPushWithoutUpstreamAndRemote(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	git(t, fx.main, "checkout", "-b", "lonely")
	if _, err := fx.engine.Push(ctx, fx.main, false, ""); !errors.Is(err, ErrNoUpstream) {
		t.Errorf("no upstream push error = %v, want ErrNoUpstream", err)
	}
	if _, err := fx.engine.Push(ctx, fx.main, false, "missing"); !errors.Is(err, ErrUnknownRemote) {
		t.Errorf("unknown remote error = %v, want ErrUnknownRemote", err)
	}
}

func TestSyncWithoutRemote(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	mustMkdir(t, repo)
	git(t, repo, "init", "-b", "main")
	git(t, repo, "config", "user.name", "Test")
	git(t, repo, "config", "user.email", "test@example.com")
	write(t, filepath.Join(repo, "a.txt"), "a\n")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-m", "base")

	engine := NewEngine(Options{})
	if _, err := engine.Fetch(t.Context(), repo, true); !errors.Is(err, ErrNoRemotes) {
		t.Errorf("Fetch error = %v, want ErrNoRemotes", err)
	}
	if _, err := engine.Push(t.Context(), repo, false, ""); !errors.Is(err, ErrNoRemotes) {
		t.Errorf("Push error = %v, want ErrNoRemotes", err)
	}
	if _, err := engine.Fetch(t.Context(), filepath.Join(root, "missing"), true); !errors.Is(err, ErrUnknownRepository) {
		t.Errorf("Fetch(missing) error = %v, want ErrUnknownRepository", err)
	}
}

func TestFetchAuthFailureStopsWithoutPrompt(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="test"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	mustMkdir(t, repo)
	git(t, repo, "init", "-b", "main")
	git(t, repo, "config", "user.name", "Test")
	git(t, repo, "config", "user.email", "test@example.com")
	write(t, filepath.Join(repo, "a.txt"), "a\n")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-m", "base")
	git(t, repo, "remote", "add", "origin", server.URL+"/repo.git")

	result, err := NewEngine(Options{}).Fetch(t.Context(), repo, false)
	if err == nil {
		t.Fatal("Fetch succeeded against an unauthenticated remote")
	}
	if !isAuthFailure(result.Output) && !isAuthFailure(err.Error()) {
		t.Errorf("output = %q, error = %v; want an authentication failure", result.Output, err)
	}
}

func TestSyncErrorClassification(t *testing.T) {
	if !isPushRejected("! [rejected] main -> main (non-fast-forward)") {
		t.Error("non-fast-forward output was not classified")
	}
	if isPushRejected("Everything up-to-date") {
		t.Error("up-to-date output was classified as rejected")
	}
	if isPushRejected("error: failed to push some refs to 'https://example.com/repo.git'") {
		t.Error("a hook failure without remote markers was classified as a remote rejection")
	}
	hookFailure := "lefthook v2.2.2 hook: pre-push\ntask: Failed to run task \"check\"\n" +
		"error: failed to push some refs to 'https://example.com/repo.git'"
	if !isPushHookRejected(hookFailure) {
		t.Error("pre-push hook output was not classified")
	}
	pushWithSuccessfulHook := "lefthook v2.2.2 hook: pre-push\n" +
		"! [rejected] main -> main (non-fast-forward)\n" +
		"error: failed to push some refs to 'https://example.com/repo.git'"
	if !isPushRejected(pushWithSuccessfulHook) {
		t.Error("a remote rejection was not classified")
	}
	if isPushHookRejected(pushWithSuccessfulHook) {
		t.Error("a remote rejection was classified as a hook failure")
	}
	if isPushHookRejected("! [rejected] main -> main (non-fast-forward)") {
		t.Error("a remote rejection was classified as a hook failure")
	}
	if !isAuthFailure("fatal: could not read Username for 'https://example.com': terminal prompts disabled") {
		t.Error("authentication failure was not classified")
	}
	if isAuthFailure("fatal: not a git repository") {
		t.Error("unrelated failure was classified as authentication")
	}
}

func TestPushReportsPrePushHookRejection(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	write(t, filepath.Join(fx.main, "hook-push.txt"), "push\n")
	git(t, fx.main, "add", "-A")
	git(t, fx.main, "commit", "-m", "commit for hook push")

	hooks := filepath.Join(fx.main, ".git", "hooks")
	mustMkdir(t, hooks)
	hook := filepath.Join(hooks, "pre-push")
	write(t, hook, "#!/bin/sh\necho 'lefthook hook: pre-push' >&2\necho 'task: Failed to run task check' >&2\nexit 1\n")
	if err := os.Chmod(hook, 0o755); err != nil {
		t.Fatal(err)
	}

	result, err := fx.engine.Push(ctx, fx.main, false, "")
	if !errors.Is(err, ErrPushHookRejected) {
		t.Fatalf("Push error = %v, want ErrPushHookRejected; output = %s", err, result.Output)
	}
	if errors.Is(err, ErrPushRejected) {
		t.Fatal("a hook failure must not match ErrPushRejected")
	}
}

func TestRedactCredentials(t *testing.T) {
	output := "fatal: unable to access 'https://user:secret@example.com/repo.git/': 403\n" +
		"ssh://git@example.com/repo.git"
	redacted := redactCredentials(output)
	if strings.Contains(redacted, "secret") || strings.Contains(redacted, "user:") {
		t.Errorf("redacted output still contains credentials: %q", redacted)
	}
	if strings.Contains(redacted, "git@example.com") {
		t.Errorf("redacted output still contains a URL user: %q", redacted)
	}
	if !strings.Contains(redacted, "https://***@example.com/repo.git") {
		t.Errorf("redacted output = %q", redacted)
	}
}

func cloneRemote(t *testing.T, fx fixture) string {
	t.Helper()
	clone := filepath.Join(fx.root, "clone")
	git(t, fx.root, "clone", "--branch", "main", fx.remote, clone)
	git(t, clone, "config", "user.name", "Test")
	git(t, clone, "config", "user.email", "test@example.com")
	git(t, clone, "config", "commit.gpgsign", "false")

	return clone
}
