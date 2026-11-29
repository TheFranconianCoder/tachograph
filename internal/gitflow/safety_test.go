package gitflow

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestSafetyMissingGitignoreAndStagedBinary(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()

	safety, err := fx.engine.Safety(ctx, fx.main)
	if err != nil {
		t.Fatalf("Safety: %v", err)
	}
	if !safety.GitignoreMissing {
		t.Error("GitignoreMissing = false, want true for a worktree without .gitignore")
	}
	if len(safety.StagedBinary) != 0 {
		t.Errorf("StagedBinary = %v, want none", safety.StagedBinary)
	}

	write(t, filepath.Join(fx.main, "blob.bin"), "a\x00b")
	write(t, filepath.Join(fx.main, "notes.txt"), "text\n")
	git(t, fx.main, "add", "blob.bin", "notes.txt")
	safety, err = fx.engine.Safety(ctx, fx.main)
	if err != nil {
		t.Fatalf("Safety: %v", err)
	}
	if !slices.Contains(safety.StagedBinary, "blob.bin") {
		t.Errorf("StagedBinary = %v, want blob.bin", safety.StagedBinary)
	}
	if slices.Contains(safety.StagedBinary, "notes.txt") {
		t.Errorf("StagedBinary = %v, text file was reported as binary", safety.StagedBinary)
	}

	write(t, filepath.Join(fx.main, ".gitignore"), "*.tmp\n")
	safety, err = fx.engine.Safety(ctx, fx.main)
	if err != nil {
		t.Fatalf("Safety: %v", err)
	}
	if safety.GitignoreMissing {
		t.Error("GitignoreMissing = true, want false after creating .gitignore")
	}
}
