package gitflow

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCombinePreviewAndRewrite(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	write(t, filepath.Join(fx.feature, "second.txt"), "second\n")
	git(t, fx.feature, "add", "-A")
	git(t, fx.feature, "commit", "-m", "second feature commit")
	write(t, filepath.Join(fx.feature, "third.txt"), "third\n")
	git(t, fx.feature, "add", "-A")
	git(t, fx.feature, "commit", "-m", "third feature commit")

	head := strings.TrimSpace(git(t, fx.feature, "rev-parse", "HEAD"))
	second := strings.TrimSpace(git(t, fx.feature, "rev-parse", "HEAD~1"))
	parent := strings.TrimSpace(git(t, fx.feature, "rev-parse", "HEAD~2"))

	preview, err := fx.engine.CombinePreview(ctx, fx.feature, []string{head, second})
	if err != nil {
		t.Fatalf("CombinePreview: %v", err)
	}
	if len(preview.Commits) != 2 || preview.Commits[0].Subject != "second feature commit" {
		t.Errorf("commits = %+v", preview.Commits)
	}
	if preview.Parent != parent || !preview.Clean || preview.Published {
		t.Errorf("preview = %+v", preview)
	}
	if !strings.Contains(preview.SuggestedMessage, "second feature commit") ||
		!strings.Contains(preview.SuggestedMessage, "third feature commit") {
		t.Errorf("suggested message = %q", preview.SuggestedMessage)
	}

	result, err := fx.engine.Combine(ctx, CombineOptions{
		Path:           fx.feature,
		Commits:        []string{head, second},
		Message:        "combine the last two feature commits",
		AllowPublished: true,
	})
	if err != nil {
		t.Fatalf("Combine: %v", err)
	}
	if result.Commit == "" {
		t.Errorf("result = %+v", result)
	}
	parents := strings.Fields(strings.TrimSpace(git(t, fx.feature, "rev-list", "--parents", "-1", "HEAD")))
	if len(parents) != 2 || parents[1] != parent {
		t.Errorf("combined parents = %v, want parent %s", parents, parent)
	}
	if subject := strings.TrimSpace(git(t, fx.feature, "log", "-1", "--format=%s")); subject != "combine the last two feature commits" {
		t.Errorf("subject = %q", subject)
	}
	if author := strings.TrimSpace(git(t, fx.feature, "log", "-1", "--format=%an")); author != "Test" {
		t.Errorf("author = %q", author)
	}
	files := git(t, fx.feature, "ls-tree", "-r", "--name-only", "HEAD")
	for _, path := range []string{"feature.txt", "second.txt", "third.txt"} {
		if !strings.Contains(files, path) {
			t.Errorf("combined tree is missing %s: %q", path, files)
		}
	}
}

func TestCombineRejectsInvalidSelections(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	write(t, filepath.Join(fx.feature, "second.txt"), "second\n")
	git(t, fx.feature, "add", "-A")
	git(t, fx.feature, "commit", "-m", "second feature commit")
	head := strings.TrimSpace(git(t, fx.feature, "rev-parse", "HEAD"))

	if _, err := fx.engine.CombinePreview(ctx, fx.feature, []string{head}); !errors.Is(err, ErrTooFewCommits) {
		t.Errorf("single commit error = %v, want ErrTooFewCommits", err)
	}
	older := strings.TrimSpace(git(t, fx.feature, "rev-parse", "HEAD~2"))
	if _, err := fx.engine.CombinePreview(ctx, fx.feature, []string{older, head}); !errors.Is(err, ErrCombineNotContiguous) {
		t.Errorf("non-contiguous error = %v, want ErrCombineNotContiguous", err)
	}
	notTip := strings.TrimSpace(git(t, fx.feature, "rev-parse", "HEAD~1"))
	notTipParent := strings.TrimSpace(git(t, fx.feature, "rev-parse", "HEAD~2"))
	if _, err := fx.engine.CombinePreview(ctx, fx.feature, []string{notTip, notTipParent}); !errors.Is(err, ErrCombineNotTip) {
		t.Errorf("non-tip error = %v, want ErrCombineNotTip", err)
	}
	if _, err := fx.engine.Combine(ctx, CombineOptions{
		Path:    fx.feature,
		Commits: []string{head, older},
		Message: "skip a commit",
	}); err == nil {
		t.Error("combining a non-contiguous selection succeeded")
	}
}

func TestCombineRejectsDirtyTarget(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	write(t, filepath.Join(fx.feature, "second.txt"), "second\n")
	git(t, fx.feature, "add", "-A")
	git(t, fx.feature, "commit", "-m", "second feature commit")
	head := strings.TrimSpace(git(t, fx.feature, "rev-parse", "HEAD"))
	previous := strings.TrimSpace(git(t, fx.feature, "rev-parse", "HEAD~1"))
	write(t, filepath.Join(fx.feature, "feature.txt"), "dirty\n")

	preview, err := fx.engine.CombinePreview(ctx, fx.feature, []string{head, previous})
	if err != nil {
		t.Fatalf("CombinePreview: %v", err)
	}
	if preview.Clean {
		t.Error("preview reported a dirty worktree as clean")
	}
	if _, err := fx.engine.Combine(ctx, CombineOptions{
		Path:    fx.feature,
		Commits: []string{head, previous},
		Message: "dirty",
	}); !errors.Is(err, ErrTargetDirty) {
		t.Errorf("Combine error = %v, want ErrTargetDirty", err)
	}
}

func TestCombineRequiresPublishedOptIn(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	write(t, filepath.Join(fx.feature, "second.txt"), "second\n")
	git(t, fx.feature, "add", "-A")
	git(t, fx.feature, "commit", "-m", "second feature commit")
	head := strings.TrimSpace(git(t, fx.feature, "rev-parse", "HEAD"))
	previous := strings.TrimSpace(git(t, fx.feature, "rev-parse", "HEAD~1"))
	if _, err := fx.engine.Combine(ctx, CombineOptions{
		Path:    fx.feature,
		Commits: []string{head, previous},
		Message: "rewrite published history",
	}); !errors.Is(err, ErrPublishedHistory) {
		t.Errorf("Combine error = %v, want ErrPublishedHistory", err)
	}
}

func TestCombineRestoresHeadAfterHookFailure(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	write(t, filepath.Join(fx.feature, "second.txt"), "second\n")
	git(t, fx.feature, "add", "-A")
	git(t, fx.feature, "commit", "-m", "second feature commit")
	head := strings.TrimSpace(git(t, fx.feature, "rev-parse", "HEAD"))
	previous := strings.TrimSpace(git(t, fx.feature, "rev-parse", "HEAD~1"))

	gitDir := strings.TrimSpace(git(t, fx.feature, "rev-parse", "--path-format=absolute", "--git-common-dir"))
	hook := filepath.Join(gitDir, "hooks", "pre-commit")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(hook) })

	if _, err := fx.engine.Combine(ctx, CombineOptions{
		Path:           fx.feature,
		Commits:        []string{head, previous},
		Message:        "hook fails",
		AllowPublished: true,
	}); err == nil {
		t.Fatal("combine succeeded despite a failing pre-commit hook")
	}
	if current := strings.TrimSpace(git(t, fx.feature, "rev-parse", "HEAD")); current != head {
		t.Errorf("HEAD = %s, want restored %s", current, head)
	}
	if staged := strings.TrimSpace(git(t, fx.feature, "diff", "--cached", "--name-only")); staged != "" {
		t.Errorf("staged files after restore = %q", staged)
	}
}
