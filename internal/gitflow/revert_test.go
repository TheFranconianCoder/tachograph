package gitflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRevertUnstagedRestoresIndexVersion(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	path := filepath.Join(fx.main, "base.txt")
	write(t, path, "staged\n")
	git(t, fx.main, "add", "base.txt")
	write(t, path, "working tree\n")

	result, err := fx.engine.Revert(ctx, fx.main, "base.txt", "", false)
	if err != nil {
		t.Fatalf("Revert unstaged: %v", err)
	}
	if !strings.Contains(result.Output, "reverted base.txt") {
		t.Errorf("output = %q", result.Output)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "staged\n" {
		t.Errorf("content = %q, want the staged version", content)
	}
	changes, err := fx.engine.Changes(ctx, fx.main)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, change := range changes {
		if change.Path == "base.txt" && change.Staged && !change.Unstaged {
			found = true
		}
	}
	if !found {
		t.Errorf("changes = %+v, want the staged change preserved", changes)
	}
}

func TestRevertStagedRestoresHead(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	path := filepath.Join(fx.main, "base.txt")
	write(t, path, "staged\n")
	git(t, fx.main, "add", "base.txt")

	if _, err := fx.engine.Revert(ctx, fx.main, "base.txt", "", true); err != nil {
		t.Fatalf("Revert staged: %v", err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "base\n" {
		t.Errorf("content = %q, want HEAD", content)
	}
	changes, err := fx.engine.Changes(ctx, fx.main)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 0 {
		t.Errorf("changes = %+v, want a clean worktree", changes)
	}
}

func TestRevertStagedNewFileRemovesIt(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	path := filepath.Join(fx.main, "staged.txt")
	write(t, path, "new\n")
	git(t, fx.main, "add", "staged.txt")

	if _, err := fx.engine.Revert(ctx, fx.main, "staged.txt", "", true); err != nil {
		t.Fatalf("Revert staged new file: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("staged new file still exists: %v", err)
	}
}

func TestRevertRejectsUntrackedFile(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	write(t, filepath.Join(fx.main, "untracked.txt"), "untracked\n")
	if _, err := fx.engine.Revert(ctx, fx.main, "untracked.txt", "", false); err == nil {
		t.Fatal("Revert accepted an untracked file")
	}
	if _, err := os.Stat(filepath.Join(fx.main, "untracked.txt")); err != nil {
		t.Errorf("untracked file was removed: %v", err)
	}
}

func TestRevertStagedRenameRestoresBothPaths(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	git(t, fx.main, "mv", "base.txt", "renamed.txt")
	changes, err := fx.engine.Changes(ctx, fx.main)
	if err != nil {
		t.Fatal(err)
	}
	var oldPath string
	for _, change := range changes {
		if change.Path == "renamed.txt" && change.Staged {
			oldPath = change.OldPath
		}
	}
	if oldPath != "base.txt" {
		t.Fatalf("renamed change = %+v", changes)
	}
	if _, err := fx.engine.Revert(ctx, fx.main, "renamed.txt", oldPath, true); err != nil {
		t.Fatalf("Revert rename: %v", err)
	}
	if _, err := os.Stat(filepath.Join(fx.main, "base.txt")); err != nil {
		t.Errorf("old path is missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(fx.main, "renamed.txt")); !os.IsNotExist(err) {
		t.Errorf("new path still exists: %v", err)
	}
}
