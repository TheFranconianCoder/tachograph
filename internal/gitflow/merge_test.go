package gitflow

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMergeFastForward(t *testing.T) {
	repo := mergeRepo(t)
	ctx := t.Context()
	engine := NewEngine(Options{})

	preview, err := engine.SquashPreview(ctx, repo, "feature")
	if err != nil {
		t.Fatalf("SquashPreview: %v", err)
	}
	if !preview.CanFastForward || preview.Ahead != 1 || preview.Behind != 0 {
		t.Errorf("preview = %+v, want a fast-forward", preview)
	}
	featureHead := strings.TrimSpace(git(t, repo, "rev-parse", "feature"))
	result, err := engine.Merge(ctx, MergeOptions{
		Target: repo,
		Source: "feature",
		Mode:   MergeModeFastForward,
	})
	if err != nil {
		t.Fatalf("Merge(ff-only): %v", err)
	}
	if result.Commit != featureHead {
		t.Errorf("commit = %s, want %s", result.Commit, featureHead)
	}
	if head := strings.TrimSpace(git(t, repo, "rev-parse", "HEAD")); head != featureHead {
		t.Errorf("HEAD = %s, want %s", head, featureHead)
	}
}

func TestMergeCreatesMergeCommit(t *testing.T) {
	repo := mergeRepo(t)
	ctx := t.Context()
	engine := NewEngine(Options{})

	result, err := engine.Merge(ctx, MergeOptions{
		Target:  repo,
		Source:  "feature",
		Mode:    MergeModeCommit,
		Message: "merge feature",
	})
	if err != nil {
		t.Fatalf("Merge(merge): %v", err)
	}
	if result.Commit == "" {
		t.Fatalf("result = %+v", result)
	}
	parents := strings.Fields(strings.TrimSpace(git(t, repo, "rev-list", "--parents", "-1", "HEAD")))
	if len(parents) != 3 {
		t.Errorf("parents = %v, want a merge commit", parents)
	}
	if subject := strings.TrimSpace(git(t, repo, "log", "-1", "--format=%s")); subject != "merge feature" {
		t.Errorf("subject = %q", subject)
	}
}

func TestMergeConflictAndAbort(t *testing.T) {
	repo := mergeRepo(t)
	ctx := t.Context()
	engine := NewEngine(Options{})
	write(t, filepath.Join(repo, "conflict.txt"), "taget\n")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-m", "target conflict")
	git(t, repo, "checkout", "feature")
	write(t, filepath.Join(repo, "conflict.txt"), "source\n")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-m", "source conflict")
	git(t, repo, "checkout", "main")
	before := strings.TrimSpace(git(t, repo, "rev-parse", "HEAD"))

	_, err := engine.Merge(ctx, MergeOptions{
		Target:  repo,
		Source:  "feature",
		Mode:    MergeModeCommit,
		Message: "merge feature",
	})
	if !errors.Is(err, ErrMergeConflicts) {
		t.Fatalf("Merge error = %v, want ErrMergeConflicts", err)
	}
	if _, err := engine.AbortMerge(ctx, repo); err != nil {
		t.Fatalf("AbortMerge: %v", err)
	}
	if after := strings.TrimSpace(git(t, repo, "rev-parse", "HEAD")); after != before {
		t.Errorf("HEAD = %s, want %s", after, before)
	}
	if status := strings.TrimSpace(git(t, repo, "status", "--porcelain")); status != "" {
		t.Errorf("status after abort = %q", status)
	}
	if _, err := engine.AbortMerge(ctx, repo); !errors.Is(err, ErrNoPendingSquash) {
		t.Errorf("second abort error = %v, want ErrNoPendingSquash", err)
	}
}

func TestMergeFastForwardRejectsDivergedTarget(t *testing.T) {
	repo := mergeRepo(t)
	ctx := t.Context()
	engine := NewEngine(Options{})
	write(t, filepath.Join(repo, "main.txt"), "main\n")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-m", "advance main")

	if _, err := engine.Merge(ctx, MergeOptions{
		Target: repo,
		Source: "feature",
		Mode:   MergeModeFastForward,
	}); !errors.Is(err, ErrNotFastForward) {
		t.Errorf("Merge(ff-only) error = %v, want ErrNotFastForward", err)
	}
}

func TestMergeMainIntoLinkedWorktree(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()

	preview, err := fx.engine.SquashPreview(ctx, fx.feature, "main")
	if err != nil {
		t.Fatalf("SquashPreview: %v", err)
	}
	if preview.Ahead != 1 || preview.Behind != 1 {
		t.Errorf("preview ahead/behind = %d/%d, want 1/1", preview.Ahead, preview.Behind)
	}
	if preview.CanFastForward {
		t.Error("preview reports a fast-forward for diverged branches")
	}

	result, err := fx.engine.Merge(ctx, MergeOptions{
		Target:  fx.feature,
		Source:  "main",
		Mode:    MergeModeCommit,
		Message: "Merge branch 'main'",
	})
	if err != nil {
		t.Fatalf("Merge(main into the feature worktree): %v", err)
	}
	if result.Commit == "" {
		t.Fatalf("result = %+v", result)
	}
	if branch := strings.TrimSpace(git(t, fx.feature, "symbolic-ref", "--short", "HEAD")); branch != "feature" {
		t.Errorf("branch = %q, want feature", branch)
	}
	parents := strings.Fields(strings.TrimSpace(git(t, fx.feature, "rev-list", "--parents", "-1", "HEAD")))
	if len(parents) != 3 {
		t.Errorf("parents = %v, want a merge commit", parents)
	}
	if behind := strings.TrimSpace(git(t, fx.feature, "rev-list", "--count", "HEAD..main")); behind != "0" {
		t.Errorf("feature worktree is %s commits behind main", behind)
	}
	if _, err := os.Stat(filepath.Join(fx.feature, "main.txt")); err != nil {
		t.Errorf("main.txt missing from the feature worktree: %v", err)
	}
}

func mergeRepo(t *testing.T) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	mustMkdir(t, repo)
	git(t, repo, "init", "-b", "main")
	git(t, repo, "config", "user.name", "Test")
	git(t, repo, "config", "user.email", "test@example.com")
	git(t, repo, "config", "commit.gpgsign", "false")
	write(t, filepath.Join(repo, "base.txt"), "base\n")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-m", "base")
	git(t, repo, "checkout", "-b", "feature")
	write(t, filepath.Join(repo, "feature.txt"), "feature\n")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-m", "feature work")
	git(t, repo, "checkout", "main")

	return repo
}
