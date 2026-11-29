package gitflow

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSquashPreviewAndMerge(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()

	preview, err := fx.engine.SquashPreview(ctx, fx.main, "feature")
	if err != nil {
		t.Fatalf("SquashPreview: %v", err)
	}
	if !preview.Clean || preview.Unrelated || preview.Ahead != 1 {
		t.Errorf("preview = %+v", preview)
	}
	if len(preview.Commits) != 1 || preview.Commits[0].Subject != "add feature" {
		t.Errorf("commits = %+v", preview.Commits)
	}
	if strings.TrimSpace(preview.SuggestedMessage) != "add feature" {
		t.Errorf("suggested message = %q", preview.SuggestedMessage)
	}

	headBefore := strings.TrimSpace(git(t, fx.main, "rev-parse", "HEAD"))
	result, err := fx.engine.Squash(ctx, SquashOptions{
		Target:  fx.main,
		Source:  "feature",
		Message: "integrate the feature",
	})
	if err != nil {
		t.Fatalf("Squash: %v", err)
	}
	if result.Commit == "" || result.Commit == headBefore {
		t.Errorf("result = %+v", result)
	}
	if subject := strings.TrimSpace(git(t, fx.main, "log", "-1", "--format=%s")); subject != "integrate the feature" {
		t.Errorf("subject = %q", subject)
	}
	parents := strings.Fields(strings.TrimSpace(git(t, fx.main, "rev-list", "--parents", "-1", "HEAD")))
	if len(parents) != 2 {
		t.Errorf("squash commit parents = %v, want one parent (no merge commit)", parents)
	}
	if files := git(t, fx.main, "show", "--format=", "--name-only", "HEAD"); !strings.Contains(files, "feature.txt") {
		t.Errorf("squashed files = %q", files)
	}
	if _, err := os.Stat(filepath.Join(fx.main, ".git", "SQUASH_MSG")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("SQUASH_MSG still exists after the squash commit")
	}
}

func TestSquashCombinesMultipleCommits(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	write(t, filepath.Join(fx.feature, "second.txt"), "second\n")
	git(t, fx.feature, "add", "-A")
	git(t, fx.feature, "commit", "-m", "second feature commit")

	preview, err := fx.engine.SquashPreview(ctx, fx.main, "feature")
	if err != nil {
		t.Fatalf("SquashPreview: %v", err)
	}
	if preview.Ahead != 2 || len(preview.Commits) != 2 {
		t.Errorf("preview = %+v", preview)
	}
	if preview.SuggestedMessage != "" {
		t.Errorf("suggested message = %q, want empty for multiple commits", preview.SuggestedMessage)
	}

	headBefore := strings.TrimSpace(git(t, fx.main, "rev-parse", "HEAD"))
	result, err := fx.engine.Squash(ctx, SquashOptions{
		Target:  fx.main,
		Source:  "feature",
		Message: "combine both feature commits",
	})
	if err != nil {
		t.Fatalf("Squash: %v", err)
	}
	if count := strings.TrimSpace(git(t, fx.main, "rev-list", "--count", headBefore+"..HEAD")); count != "1" {
		t.Errorf("new commits = %s, want 1", count)
	}
	files := git(t, fx.main, "show", "--format=", "--name-only", "HEAD")
	if !strings.Contains(files, "feature.txt") || !strings.Contains(files, "second.txt") {
		t.Errorf("squashed files = %q", files)
	}
	if result.Commit == "" {
		t.Errorf("result = %+v", result)
	}
}

func TestSquashRejectsDirtyTarget(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	write(t, filepath.Join(fx.main, "base.txt"), "dirty\n")

	preview, err := fx.engine.SquashPreview(ctx, fx.main, "feature")
	if err != nil {
		t.Fatalf("SquashPreview: %v", err)
	}
	if preview.Clean {
		t.Error("preview reported a dirty target as clean")
	}
	if _, err := fx.engine.Squash(ctx, SquashOptions{Target: fx.main, Source: "feature", Message: "no"}); !errors.Is(err, ErrTargetDirty) {
		t.Errorf("Squash error = %v, want ErrTargetDirty", err)
	}
}

func TestSquashNothingToDo(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	if _, err := fx.engine.Squash(ctx, SquashOptions{Target: fx.main, Source: "main", Message: "same"}); !errors.Is(err, ErrNothingToSquash) {
		t.Errorf("Squash error = %v, want ErrNothingToSquash", err)
	}
}

func TestSquashUnrelatedHistories(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	git(t, fx.main, "checkout", "--orphan", "lonely")
	git(t, fx.main, "rm", "-rf", "--cached", ".")
	write(t, filepath.Join(fx.main, "lonely.txt"), "lonely\n")
	git(t, fx.main, "add", "-A")
	git(t, fx.main, "commit", "-m", "lonely root")
	git(t, fx.main, "checkout", "main")

	preview, err := fx.engine.SquashPreview(ctx, fx.main, "lonely")
	if err != nil {
		t.Fatalf("SquashPreview: %v", err)
	}
	if !preview.Unrelated {
		t.Error("preview did not report unrelated histories")
	}
	if _, err := fx.engine.Squash(ctx, SquashOptions{Target: fx.main, Source: "lonely", Message: "no"}); !errors.Is(err, ErrUnrelated) {
		t.Errorf("Squash error = %v, want ErrUnrelated", err)
	}
	if _, err := fx.engine.Squash(ctx, SquashOptions{
		Target:         fx.main,
		Source:         "lonely",
		Message:        "allow unrelated",
		AllowUnrelated: true,
	}); err != nil {
		t.Fatalf("Squash(allow unrelated): %v", err)
	}
}

func TestSquashConflictAndAbort(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	git(t, fx.main, "checkout", "-b", "conflict")
	write(t, filepath.Join(fx.main, "base.txt"), "conflict\n")
	git(t, fx.main, "commit", "-am", "conflict change")
	git(t, fx.main, "checkout", "main")
	write(t, filepath.Join(fx.main, "base.txt"), "main\n")
	git(t, fx.main, "commit", "-am", "main change")
	targetHead := strings.TrimSpace(git(t, fx.main, "rev-parse", "HEAD"))

	_, err := fx.engine.Squash(ctx, SquashOptions{
		Target:  fx.main,
		Source:  "conflict",
		Message: "should conflict",
	})
	var conflict *SquashConflictError
	if !errors.As(err, &conflict) || !errors.Is(err, ErrSquashConflicts) {
		t.Fatalf("Squash error = %v, want SquashConflictError", err)
	}
	if len(conflict.Paths) != 1 || conflict.Paths[0] != "base.txt" {
		t.Errorf("conflict paths = %v", conflict.Paths)
	}
	if !fileExists(filepath.Join(fx.main, ".git", "SQUASH_MSG")) {
		t.Error("SQUASH_MSG is missing after a conflict")
	}
	if _, err := fx.engine.Commit(ctx, fx.main, "resolve"); !errors.Is(err, ErrConflicts) {
		t.Errorf("commit error = %v, want ErrConflicts", err)
	}

	abort, err := fx.engine.AbortSquash(ctx, fx.main)
	if err != nil {
		t.Fatalf("AbortSquash: %v", err)
	}
	if abort.State != "succeeded" {
		t.Errorf("abort = %+v", abort)
	}
	if head := strings.TrimSpace(git(t, fx.main, "rev-parse", "HEAD")); head != targetHead {
		t.Errorf("target head = %s, want %s", head, targetHead)
	}
	if fileExists(filepath.Join(fx.main, ".git", "SQUASH_MSG")) {
		t.Error("SQUASH_MSG still exists after abort")
	}
	if _, err := fx.engine.AbortSquash(ctx, fx.main); !errors.Is(err, ErrNoPendingSquash) {
		t.Errorf("second abort error = %v, want ErrNoPendingSquash", err)
	}
}

func TestSquashHookFailureKeepsPendingState(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	gitDir := strings.TrimSpace(git(t, fx.main, "rev-parse", "--path-format=absolute", "--git-common-dir"))
	hook := filepath.Join(gitDir, "hooks", "pre-commit")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(hook) })

	if _, err := fx.engine.Squash(ctx, SquashOptions{Target: fx.main, Source: "feature", Message: "hook fails"}); err == nil {
		t.Fatal("squash succeeded despite a failing pre-commit hook")
	}
	if !fileExists(filepath.Join(fx.main, ".git", "SQUASH_MSG")) {
		t.Error("SQUASH_MSG is missing after the failed commit")
	}
	if _, err := fx.engine.AbortSquash(ctx, fx.main); err != nil {
		t.Fatalf("AbortSquash: %v", err)
	}
}
