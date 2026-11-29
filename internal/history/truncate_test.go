package history

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheFranconianCoder/tachograph/internal/diffview"
)

// The shared renderer bounds the patch itself. The timeline must still report
// that it was cut instead of silently showing a partial diff.
func TestSnapshotDetailReportsTruncation(t *testing.T) {
	ctx := t.Context()
	base := t.TempDir()
	project := filepath.Join(base, "project")
	worktree := filepath.Join(base, "worktree")
	store := New(filepath.Join(base, "history"))

	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	mustGit(t, project, "init", "-b", "main")
	mustGit(t, project, "config", "user.name", "Test")
	mustGit(t, project, "config", "user.email", "test@example.com")
	mustGit(t, project, "config", "commit.gpgsign", "false")
	writeFile(t, filepath.Join(project, "a.txt"), "base\n")
	mustGit(t, project, "add", "-A")
	mustGit(t, project, "commit", "-m", "base")
	mustGit(t, project, "worktree", "add", "-b", "feature", worktree)

	recorder, err := store.Ensure(ctx, worktree)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	// Two snapshots are needed: a root snapshot is a state, not a change.
	writeFile(t, filepath.Join(worktree, "a.txt"), "one\n")
	if _, err := recorder.Snapshot(ctx); err != nil {
		t.Fatalf("initial snapshot: %v", err)
	}
	writeFile(t, filepath.Join(worktree, "big.txt"), strings.Repeat("a line of the large change\n", 20000))
	snapshot, err := recorder.Snapshot(ctx)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}

	detail, err := recorder.SnapshotDetail(ctx, snapshot.Hash)
	if err != nil {
		t.Fatalf("SnapshotDetail: %v", err)
	}
	if !detail.Truncated {
		t.Error("large diff was truncated without reporting it")
	}
	if len(detail.Diff) > diffview.MaxPatchBytes {
		t.Errorf("diff length = %d, want at most %d", len(detail.Diff), diffview.MaxPatchBytes)
	}
}
