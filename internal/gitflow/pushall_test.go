package gitflow

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestPushAllPreviewAndPush(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()

	preview, err := fx.engine.PushAllPreview(ctx, fx.main)
	if err != nil {
		t.Fatalf("PushAllPreview: %v", err)
	}
	if len(preview.Remotes) != 1 || preview.Remotes[0] != "origin" {
		t.Fatalf("remotes = %v, want origin", preview.Remotes)
	}
	if len(preview.Worktrees) != 2 || preview.Worktrees[0].Path != fx.main {
		t.Fatalf("worktrees = %+v, want main first", preview.Worktrees)
	}
	main := preview.Worktrees[0]
	if !main.Eligible || main.Action != "push" || main.Ahead != 1 || main.Remote != "origin" {
		t.Errorf("main candidate = %+v", main)
	}
	feature := preview.Worktrees[1]
	if !feature.Eligible || feature.Upstream != "origin/feature" || feature.Ahead != 0 {
		t.Errorf("feature candidate = %+v", feature)
	}

	result, err := fx.engine.PushAll(ctx, fx.main, []string{fx.main, fx.feature})
	if err != nil {
		t.Fatalf("PushAll: %v", err)
	}
	if result.State != "succeeded" || !strings.Contains(result.Output, "pushed main to origin") {
		t.Errorf("result = %+v", result)
	}
	localMain := strings.TrimSpace(git(t, fx.main, "rev-parse", "main"))
	remoteMain := strings.TrimSpace(git(t, fx.remote, "rev-parse", "main"))
	if localMain != remoteMain {
		t.Errorf("remote main = %s, want %s", remoteMain, localMain)
	}
}

func TestPushAllPublishesUnselectedBranchesOnlyWhenChosen(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	topic := filepath.Join(fx.root, "project--topic")
	git(t, fx.main, "worktree", "add", "-b", "topic", topic)
	write(t, filepath.Join(topic, "topic.txt"), "topic\n")
	git(t, topic, "add", "-A")
	git(t, topic, "commit", "-m", "topic work")

	preview, err := fx.engine.PushAllPreview(ctx, fx.main)
	if err != nil {
		t.Fatalf("PushAllPreview: %v", err)
	}
	var candidate PushCandidate
	for _, item := range preview.Worktrees {
		if item.Path == topic {
			candidate = item
		}
	}
	if !candidate.Eligible || candidate.Action != "publish" || candidate.Upstream != "" {
		t.Fatalf("topic candidate = %+v, want a publish", candidate)
	}

	// Pushing only the main worktree must not publish the new branch.
	if _, err := fx.engine.PushAll(ctx, fx.main, []string{fx.main}); err != nil {
		t.Fatalf("PushAll(main): %v", err)
	}
	if output, err := fx.engine.read(ctx, fx.remote, "rev-parse", "--verify", "--quiet", "refs/heads/topic"); err == nil && strings.TrimSpace(output) != "" {
		t.Error("unselected topic branch was published")
	}

	if _, err := fx.engine.PushAll(ctx, fx.main, []string{topic}); err != nil {
		t.Fatalf("PushAll(topic): %v", err)
	}
	if output, err := fx.engine.read(ctx, fx.remote, "rev-parse", "--verify", "--quiet", "refs/heads/topic"); err != nil || strings.TrimSpace(output) == "" {
		t.Errorf("topic branch was not published: %v", err)
	}
}

func TestPushAllSkipsDirtyWorktrees(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	write(t, filepath.Join(fx.main, "scratch.txt"), "scratch\n")

	preview, err := fx.engine.PushAllPreview(ctx, fx.main)
	if err != nil {
		t.Fatalf("PushAllPreview: %v", err)
	}
	for _, candidate := range preview.Worktrees {
		if candidate.Path != fx.main {
			continue
		}
		if candidate.Eligible || !candidate.Dirty || candidate.Reason == "" {
			t.Errorf("main candidate = %+v, want a blocked dirty worktree", candidate)
		}
	}

	result, err := fx.engine.PushAll(ctx, fx.main, []string{fx.main})
	if err == nil {
		t.Fatal("PushAll accepted a dirty worktree")
	}
	if result.State != "partial" || !strings.Contains(result.Output, "skipped main") {
		t.Errorf("result = %+v", result)
	}
	if _, err := fx.engine.PushAll(ctx, fx.main, []string{filepath.Join(fx.root, "outside")}); err == nil {
		t.Error("PushAll accepted a path outside the project")
	}
}

func TestPushAllRejectsDetachedWorktree(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	detached := filepath.Join(fx.root, "project--detached")
	git(t, fx.main, "worktree", "add", "--detach", detached)

	preview, err := fx.engine.PushAllPreview(ctx, fx.main)
	if err != nil {
		t.Fatalf("PushAllPreview: %v", err)
	}
	for _, candidate := range preview.Worktrees {
		if candidate.Path != detached {
			continue
		}
		if candidate.Eligible || !candidate.Detached || candidate.Reason == "" {
			t.Errorf("detached candidate = %+v", candidate)
		}
	}
}
