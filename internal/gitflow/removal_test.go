package gitflow

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorktreeDeletionPreviewAndDelete(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()

	preview, err := fx.engine.WorktreeDeletion(ctx, fx.feature)
	if err != nil {
		t.Fatalf("WorktreeDeletion: %v", err)
	}
	if preview.Main || preview.Branch != "feature" || preview.Dirty {
		t.Errorf("preview = %+v", preview)
	}
	if preview.Base != "main" || preview.Unmerged != 1 {
		t.Errorf("preview = %+v, want main base and one unmerged commit", preview)
	}

	write(t, filepath.Join(fx.feature, "scratch.txt"), "scratch\n")
	if _, err := fx.engine.DeleteWorktree(ctx, fx.feature, false); !errors.Is(err, ErrWorktreeDirty) {
		t.Errorf("dirty deletion error = %v, want ErrWorktreeDirty", err)
	}
	if _, err := os.Stat(fx.feature); err != nil {
		t.Errorf("worktree was removed without force: %v", err)
	}

	result, err := fx.engine.DeleteWorktree(ctx, fx.feature, true)
	if err != nil {
		t.Fatalf("DeleteWorktree: %v", err)
	}
	if result.State != "succeeded" || result.Branch != "feature" {
		t.Errorf("result = %+v", result)
	}
	if _, err := os.Stat(fx.feature); !os.IsNotExist(err) {
		t.Errorf("worktree still exists after deletion: %v", err)
	}
	if _, err := fx.engine.read(ctx, fx.main, "rev-parse", "--verify", "--quiet", "refs/heads/feature"); err == nil {
		t.Error("feature branch still exists after worktree deletion")
	}
	if _, err := fx.engine.read(ctx, fx.main, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/feature"); err != nil {
		t.Errorf("remote-tracking branch was deleted: %v", err)
	}
}

func TestWorktreeDeletionRejectsMainWorktree(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()

	preview, err := fx.engine.WorktreeDeletion(ctx, fx.main)
	if err != nil {
		t.Fatalf("WorktreeDeletion: %v", err)
	}
	if !preview.Main || preview.Reason == "" {
		t.Fatalf("preview = %+v, want a blocked main worktree", preview)
	}
	if _, err := fx.engine.DeleteWorktree(ctx, fx.main, true); !errors.Is(err, ErrMainWorktree) {
		t.Errorf("DeleteWorktree(main) error = %v, want ErrMainWorktree", err)
	}
}

func TestBranchDeletionMergedAndUnmerged(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()

	git(t, fx.main, "branch", "merged-topic")
	preview, err := fx.engine.BranchDeletion(ctx, fx.main, "merged-topic")
	if err != nil {
		t.Fatalf("BranchDeletion: %v", err)
	}
	if !preview.Merged || preview.Unmerged != 0 || preview.Base != "main" {
		t.Errorf("preview = %+v", preview)
	}
	result, err := fx.engine.DeleteBranch(ctx, fx.main, "merged-topic", false, preview.Commit)
	if err != nil {
		t.Fatalf("DeleteBranch: %v", err)
	}
	if result.State != "succeeded" {
		t.Errorf("result = %+v", result)
	}
	if _, err := fx.engine.read(ctx, fx.main, "rev-parse", "--verify", "--quiet", "refs/heads/merged-topic"); err == nil {
		t.Error("merged branch still exists")
	}

	git(t, fx.main, "checkout", "-b", "unmerged-topic")
	write(t, filepath.Join(fx.main, "topic.txt"), "topic\n")
	git(t, fx.main, "add", "-A")
	git(t, fx.main, "commit", "-m", "topic work")
	commit := strings.TrimSpace(git(t, fx.main, "rev-parse", "HEAD"))
	git(t, fx.main, "checkout", "main")

	preview, err = fx.engine.BranchDeletion(ctx, fx.main, "unmerged-topic")
	if err != nil {
		t.Fatalf("BranchDeletion(unmerged): %v", err)
	}
	if preview.Merged || preview.Unmerged != 1 {
		t.Errorf("preview = %+v, want one unmerged commit", preview)
	}
	if _, err := fx.engine.DeleteBranch(ctx, fx.main, "unmerged-topic", false, commit); !errors.Is(err, ErrBranchNotMerged) {
		t.Errorf("safe deletion error = %v, want ErrBranchNotMerged", err)
	}
	if _, err := fx.engine.DeleteBranch(ctx, fx.main, "unmerged-topic", true, "deadbeef"); !errors.Is(err, ErrTipChanged) {
		t.Errorf("moved branch error = %v, want ErrTipChanged", err)
	}
	if _, err := fx.engine.DeleteBranch(ctx, fx.main, "unmerged-topic", true, commit); err != nil {
		t.Fatalf("forced DeleteBranch: %v", err)
	}
	if _, err := fx.engine.read(ctx, fx.main, "rev-parse", "--verify", "--quiet", "refs/heads/unmerged-topic"); err == nil {
		t.Error("unmerged branch still exists after a forced deletion")
	}
}

func TestBranchDeletionRejectsWorktreeAndRemote(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()

	preview, err := fx.engine.BranchDeletion(ctx, fx.main, "feature")
	if err != nil {
		t.Fatalf("BranchDeletion(worktree): %v", err)
	}
	if preview.WorktreePath != fx.feature || preview.Reason == "" {
		t.Errorf("preview = %+v, want a blocked checked-out branch", preview)
	}
	if _, err := fx.engine.DeleteBranch(ctx, fx.main, "feature", true, ""); !errors.Is(err, ErrBranchCheckedOut) {
		t.Errorf("checked-out deletion error = %v, want ErrBranchCheckedOut", err)
	}

	if _, err := fx.engine.DeleteBranch(ctx, fx.main, "origin/feature", true, ""); !errors.Is(err, ErrUnknownRef) {
		t.Errorf("remote deletion error = %v, want ErrUnknownRef", err)
	}
	if _, err := fx.engine.DeleteBranch(ctx, fx.main, "-D", true, ""); !errors.Is(err, ErrUnknownRef) {
		t.Errorf("option-like deletion error = %v, want ErrUnknownRef", err)
	}
}
