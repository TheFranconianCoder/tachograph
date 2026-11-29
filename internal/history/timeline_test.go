package history

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/TheFranconianCoder/tachograph/internal/difft"
)

func TestTimelineAndSnapshotDetail(t *testing.T) {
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
	if recorder.Worktree.ID == "" {
		t.Fatal("Ensure returned an empty worktree ID")
	}

	known, err := store.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	found := false
	for _, entry := range known {
		if filepath.Clean(entry.Path) != filepath.Clean(worktree) {
			continue
		}
		found = true
		if entry.ID != recorder.Worktree.ID {
			t.Errorf("known worktree ID = %q, want %q", entry.ID, recorder.Worktree.ID)
		}
		rebuilt := store.RecorderFromKnown(entry)
		if rebuilt.Worktree.ID != recorder.Worktree.ID {
			t.Errorf("known recorder ID = %q, want %q", rebuilt.Worktree.ID, recorder.Worktree.ID)
		}
		if rebuilt.Project.MainWorktree != project {
			t.Errorf("known recorder main worktree = %q, want %q", rebuilt.Project.MainWorktree, project)
		}
	}
	if !found {
		t.Fatalf("List did not return the ensured worktree %s", worktree)
	}

	writeFile(t, filepath.Join(worktree, "a.txt"), "one\n")
	first, err := recorder.Snapshot(ctx)
	if err != nil {
		t.Fatalf("first snapshot: %v", err)
	}
	afterInitial, err := recorder.Timeline(ctx, 50, 0, "")
	if err != nil {
		t.Fatalf("Timeline after initialization: %v", err)
	}
	if len(afterInitial.Entries) != 0 {
		t.Errorf("timeline after initialization = %+v, want no entries", afterInitial.Entries)
	}
	writeFile(t, filepath.Join(worktree, "a.txt"), "two\n")
	second, err := recorder.Snapshot(ctx)
	if err != nil {
		t.Fatalf("second snapshot: %v", err)
	}
	writeFile(t, filepath.Join(worktree, "b.txt"), "new file\n")
	third, err := recorder.Snapshot(ctx)
	if err != nil {
		t.Fatalf("third snapshot: %v", err)
	}

	page, err := recorder.Timeline(ctx, 50, 0, "")
	if err != nil {
		t.Fatalf("Timeline: %v", err)
	}
	if len(page.Entries) != 2 {
		t.Fatalf("timeline entries = %d, want 2 snapshots after initialization", len(page.Entries))
	}
	if page.HasMore {
		t.Error("HasMore = true, want false")
	}
	newest := page.Entries[0]
	if newest.Kind != "snapshot" || newest.Branch != "feature" || newest.Head == "" {
		t.Errorf("newest entry = %+v, want a feature snapshot with head", newest)
	}
	if newest.Hash != third.Hash {
		t.Errorf("newest hash = %s, want %s", newest.Hash, third.Hash)
	}
	if last := page.Entries[len(page.Entries)-1]; last.Hash != second.Hash {
		t.Errorf("oldest entry = %s, want the first post-initialization snapshot %s", last.Hash, second.Hash)
	}

	limited, err := recorder.Timeline(ctx, 1, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(limited.Entries) != 1 || !limited.HasMore {
		t.Errorf("limited page = %d entries, hasMore=%v; want 1,true", len(limited.Entries), limited.HasMore)
	}
	next, err := recorder.Timeline(ctx, 1, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Entries) != 1 || next.HasMore {
		t.Errorf("second page = %d entries, hasMore=%v; want 1,false", len(next.Entries), next.HasMore)
	}
	if next.Entries[0].Hash == limited.Entries[0].Hash {
		t.Error("offset did not advance the timeline")
	}

	filtered, err := recorder.Timeline(ctx, 50, 0, "b.txt")
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered.Entries) != 1 || filtered.Entries[0].Hash != third.Hash {
		t.Errorf("b.txt timeline = %+v, want only the commit that added b.txt", filtered.Entries)
	}

	partial, err := recorder.Timeline(ctx, 50, 0, "b.tx")
	if err != nil {
		t.Fatal(err)
	}
	if len(partial.Entries) != 1 || partial.Entries[0].Hash != third.Hash {
		t.Errorf("b.tx timeline = %+v, want the same commit as the exact path", partial.Entries)
	}

	detail, err := recorder.SnapshotDetail(ctx, third.Hash, "")
	if err != nil {
		t.Fatalf("SnapshotDetail: %v", err)
	}
	if detail.Kind != "snapshot" || len(detail.Files) != 1 || detail.Files[0].Path != "b.txt" {
		t.Errorf("detail = %+v, want one added b.txt", detail)
	}
	if !strings.Contains(detail.Diff, "+new file") {
		t.Errorf("diff = %q, want the added line", detail.Diff)
	}

	firstDetail, err := recorder.SnapshotDetail(ctx, first.Hash, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(firstDetail.Files) != 1 || firstDetail.Files[0].Status != "A" {
		t.Errorf("first snapshot files = %+v, want an added a.txt", firstDetail.Files)
	}

	baseHash := mustGit(t, recorder.Placeholder, "rev-list", "--max-parents=0", "HEAD")
	baseDetail, err := recorder.SnapshotDetail(ctx, baseHash, "")
	if err != nil {
		t.Fatal(err)
	}
	if baseDetail.Kind != "base" || len(baseDetail.Files) != 0 || baseDetail.Diff != "" {
		t.Errorf("base detail = %+v, want no files and no diff", baseDetail)
	}

	if _, err := recorder.SnapshotDetail(ctx, "../../etc/passwd", ""); err == nil {
		t.Error("SnapshotDetail accepted an invalid hash")
	}
	if _, err := recorder.SnapshotDetail(ctx, strings.Repeat("0", 40), ""); !errors.Is(err, ErrSnapshotNotFound) {
		t.Errorf("SnapshotDetail(missing) error = %v, want ErrSnapshotNotFound", err)
	}
}

func TestTimelineShowsCompleteMainWorktreeHistory(t *testing.T) {
	ctx := t.Context()
	base := t.TempDir()
	project := filepath.Join(base, "project")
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

	recorder, err := store.Ensure(ctx, project)
	if err != nil {
		t.Fatalf("Ensure(main worktree): %v", err)
	}
	if !recorder.isMainWorktree() {
		t.Fatal("recorder is not marked as the main worktree")
	}

	writeFile(t, filepath.Join(project, "a.txt"), "one\n")
	initial, err := recorder.Snapshot(ctx)
	if err != nil {
		t.Fatalf("initial snapshot: %v", err)
	}
	writeFile(t, filepath.Join(project, "a.txt"), "two\n")
	second, err := recorder.Snapshot(ctx)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}

	page, err := recorder.Timeline(ctx, 50, 0, "")
	if err != nil {
		t.Fatalf("Timeline: %v", err)
	}
	if len(page.Entries) != 3 {
		t.Fatalf("timeline entries = %+v, want base, initial copy and diff", page.Entries)
	}
	if oldest := page.Entries[len(page.Entries)-1]; oldest.Kind != "base" {
		t.Errorf("oldest entry kind = %q, want base", oldest.Kind)
	}
	hashes := map[string]bool{}
	for _, entry := range page.Entries {
		hashes[entry.Hash] = true
	}
	if !hashes[initial.Hash] || !hashes[second.Hash] {
		t.Errorf("timeline hashes = %v, want the initial copy and the diff", hashes)
	}
}

func TestSnapshotDetailMultipleFiles(t *testing.T) {
	recorder, worktree := newRevertRecorder(t)
	ctx := t.Context()

	writeFile(t, filepath.Join(worktree, "a.txt"), "one\n")
	writeFile(t, filepath.Join(worktree, "b.txt"), "one\n")
	if _, err := recorder.Snapshot(ctx); err != nil {
		t.Fatalf("initial snapshot: %v", err)
	}
	writeFile(t, filepath.Join(worktree, "a.txt"), "two\n")
	writeFile(t, filepath.Join(worktree, "b.txt"), "two\n")
	snapshot, err := recorder.Snapshot(ctx)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}

	detail, err := recorder.SnapshotDetail(ctx, snapshot.Hash, "a.txt", "b.txt")
	if err != nil {
		t.Fatalf("SnapshotDetail: %v", err)
	}
	if !strings.Contains(detail.Diff, "a.txt") || !strings.Contains(detail.Diff, "b.txt") {
		t.Errorf("diff = %q, want both files", detail.Diff)
	}
	if detail.File != "a.txt" {
		t.Errorf("File = %q, want a.txt", detail.File)
	}

	scoped, err := recorder.SnapshotDetail(ctx, snapshot.Hash, "a.txt")
	if err != nil {
		t.Fatalf("SnapshotDetail(a.txt): %v", err)
	}
	if !strings.Contains(scoped.Diff, "a.txt") || strings.Contains(scoped.Diff, "b.txt") {
		t.Errorf("scoped diff = %q, want only a.txt", scoped.Diff)
	}
}

func TestTimelineHidesArchiveAndInitialCopy(t *testing.T) {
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
	writeFile(t, filepath.Join(worktree, "a.txt"), "one\n")
	if _, err := recorder.Snapshot(ctx); err != nil {
		t.Fatalf("initial snapshot: %v", err)
	}
	writeFile(t, filepath.Join(worktree, "a.txt"), "two\n")
	if _, err := recorder.Snapshot(ctx); err != nil {
		t.Fatalf("snapshot: %v", err)
	}

	// Drop everything except the tip and archive the state before it. The
	// initial source copy survives only as an archive root.
	opts := RetentionOptions{
		KeepMinimum: 1,
		MaxAge:      time.Nanosecond,
		Archive:     true,
	}
	if _, err := store.CompactProject(ctx, recorder.Project.Dir, opts); err != nil {
		t.Fatalf("CompactProject: %v", err)
	}

	page, err := recorder.Timeline(ctx, 50, 0, "")
	if err != nil {
		t.Fatalf("Timeline: %v", err)
	}
	if len(page.Entries) != 1 {
		t.Fatalf("timeline entries = %+v, want only the real diff", page.Entries)
	}
	if page.Entries[0].Kind != "snapshot" {
		t.Errorf("entry kind = %q, want snapshot", page.Entries[0].Kind)
	}
}

func TestSnapshotDetailUsesDifftAndFallsBackToGit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fixture")
	}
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

	fake := filepath.Join(base, "difft")
	script := "#!/bin/sh\nprintf 'CONTEXT=%s\\n' \"$DFT_CONTEXT\"\nprintf 'TAB=%s\\n' \"$DFT_TAB_WIDTH\"\nprintf '\\033[91mSTRUCTURAL DIFF\\033[0m\\n'\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	store.Diff = difft.Tool{Name: "difft", Path: fake}
	store.DiffTabWidth = 6

	recorder, err := store.Ensure(ctx, worktree)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	writeFile(t, filepath.Join(worktree, "a.txt"), "one\n")
	snapshot, err := recorder.Snapshot(ctx)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}

	detail, err := recorder.SnapshotDetail(ctx, snapshot.Hash, "")
	if err != nil {
		t.Fatalf("SnapshotDetail: %v", err)
	}
	if detail.DiffTool != "difft" {
		t.Errorf("DiffTool = %q, want difft", detail.DiffTool)
	}
	if !strings.Contains(detail.Diff, "STRUCTURAL DIFF") {
		t.Errorf("diff = %q, want the external diff output", detail.Diff)
	}
	if !strings.Contains(detail.Diff, "CONTEXT=1") {
		t.Errorf("diff = %q, want DFT_CONTEXT=1", detail.Diff)
	}
	if !strings.Contains(detail.Diff, "TAB=6") {
		t.Errorf("diff = %q, want DFT_TAB_WIDTH=6", detail.Diff)
	}
	if !strings.Contains(detail.Diff, "\x1b[91m") {
		t.Errorf("diff = %q, want the ANSI colour codes preserved", detail.Diff)
	}

	// A missing binary must not break the timeline: Git's unified diff is the
	// fallback.
	recorder.Diff = difft.Tool{Name: "difft", Path: filepath.Join(base, "missing")}
	fallback, err := recorder.SnapshotDetail(ctx, snapshot.Hash, "")
	if err != nil {
		t.Fatalf("SnapshotDetail fallback: %v", err)
	}
	if fallback.DiffTool != "git" {
		t.Errorf("fallback DiffTool = %q, want git", fallback.DiffTool)
	}
	if !strings.Contains(fallback.Diff, "+one") {
		t.Errorf("fallback diff = %q, want the git patch", fallback.Diff)
	}
}

func TestGitDiffExpandsTabs(t *testing.T) {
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
	writeFile(t, filepath.Join(project, "a.txt"), "\tbase\n")
	mustGit(t, project, "add", "-A")
	mustGit(t, project, "commit", "-m", "base")
	mustGit(t, project, "worktree", "add", "-b", "feature", worktree)

	recorder, err := store.Ensure(ctx, worktree)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	writeFile(t, filepath.Join(worktree, "a.txt"), "\tchanged\n")
	snapshot, err := recorder.Snapshot(ctx)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}

	detail, err := recorder.SnapshotDetail(ctx, snapshot.Hash, "")
	if err != nil {
		t.Fatalf("SnapshotDetail: %v", err)
	}
	if strings.Contains(detail.Diff, "\t") {
		t.Errorf("diff = %q, want tabs expanded", detail.Diff)
	}
	if !strings.Contains(detail.Diff, "+    changed") {
		t.Errorf("diff = %q, want the default four-space tab width", detail.Diff)
	}

	recorder.DiffTabWidth = 2
	detail, err = recorder.SnapshotDetail(ctx, snapshot.Hash, "")
	if err != nil {
		t.Fatalf("SnapshotDetail(tabWidth=2): %v", err)
	}
	if !strings.Contains(detail.Diff, "+  changed") {
		t.Errorf("diff = %q, want the configured two-space tab width", detail.Diff)
	}
}

func TestSnapshotDetailScopesDiffToFile(t *testing.T) {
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
	writeFile(t, filepath.Join(project, "a.txt"), "a1\n")
	writeFile(t, filepath.Join(project, "b.txt"), "b1\n")
	mustGit(t, project, "add", "-A")
	mustGit(t, project, "commit", "-m", "base")
	mustGit(t, project, "worktree", "add", "-b", "feature", worktree)

	recorder, err := store.Ensure(ctx, worktree)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	writeFile(t, filepath.Join(worktree, "a.txt"), "a2\n")
	writeFile(t, filepath.Join(worktree, "b.txt"), "b2\n")
	snapshot, err := recorder.Snapshot(ctx)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}

	full, err := recorder.SnapshotDetail(ctx, snapshot.Hash, "")
	if err != nil {
		t.Fatalf("SnapshotDetail: %v", err)
	}
	if len(full.Files) != 2 {
		t.Fatalf("files = %d, want 2", len(full.Files))
	}
	if !strings.Contains(full.Diff, "a/a.txt") || !strings.Contains(full.Diff, "b/b.txt") {
		t.Errorf("full diff does not contain both files: %q", full.Diff)
	}

	scoped, err := recorder.SnapshotDetail(ctx, snapshot.Hash, "a.txt")
	if err != nil {
		t.Fatalf("SnapshotDetail(a.txt): %v", err)
	}
	if scoped.File != "a.txt" {
		t.Errorf("File = %q, want a.txt", scoped.File)
	}
	if len(scoped.Files) != 2 {
		t.Errorf("scoped files = %d, want the complete list of 2", len(scoped.Files))
	}
	if !strings.Contains(scoped.Diff, "+a2") {
		t.Errorf("scoped diff = %q, want the a.txt change", scoped.Diff)
	}
	if strings.Contains(scoped.Diff, "b/b.txt") || strings.Contains(scoped.Diff, "+b2") {
		t.Errorf("scoped diff leaked b.txt: %q", scoped.Diff)
	}

	if _, err := recorder.SnapshotDetail(ctx, snapshot.Hash, "missing.txt"); !errors.Is(err, ErrFileNotInSnapshot) {
		t.Errorf("SnapshotDetail(missing.txt) error = %v, want ErrFileNotInSnapshot", err)
	}
}

func TestClassifySubject(t *testing.T) {
	cases := []struct {
		subject string
		kind    string
		branch  string
		head    string
	}{
		{"snap: 2026-11-06T12:00:00Z [feature@1a2b3c4]", "snapshot", "feature", "1a2b3c4"},
		{"snap: 2026-11-06T12:00:00Z [main@abc]", "snapshot", "main", "abc"},
		{"base: history initialized", "base", "", ""},
		{"archive: 2026-07-01T12:00:00Z", "archive", "", ""},
		{"something else", "commit", "", ""},
	}
	for _, test := range cases {
		kind, branch, head := classifySubject(test.subject)
		if kind != test.kind || branch != test.branch || head != test.head {
			t.Errorf("classifySubject(%q) = %q,%q,%q; want %q,%q,%q",
				test.subject, kind, branch, head, test.kind, test.branch, test.head)
		}
	}
}

func TestSnapshotRange(t *testing.T) {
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

	snapshots := make([]Snapshot, 0, 4)
	for i, content := range []string{"one\n", "two\n"} {
		writeFile(t, filepath.Join(worktree, "a.txt"), content)
		snapshot, err := recorder.Snapshot(ctx)
		if err != nil {
			t.Fatalf("snapshot %d: %v", i, err)
		}
		snapshots = append(snapshots, snapshot)
	}
	writeFile(t, filepath.Join(worktree, "b.txt"), "new\n")
	if snapshot, err := recorder.Snapshot(ctx); err != nil {
		t.Fatalf("snapshot b: %v", err)
	} else {
		snapshots = append(snapshots, snapshot)
	}
	writeFile(t, filepath.Join(worktree, "a.txt"), "three\n")
	if snapshot, err := recorder.Snapshot(ctx); err != nil {
		t.Fatalf("snapshot three: %v", err)
	} else {
		snapshots = append(snapshots, snapshot)
	}

	// snapshots[1] through snapshots[3] are three contiguous changes.
	detail, err := recorder.RangeDetail(ctx, snapshots[1].Hash, snapshots[3].Hash, "")
	if err != nil {
		t.Fatalf("RangeDetail: %v", err)
	}
	if detail.Kind != "range" || detail.From != snapshots[1].Hash || detail.Hash != snapshots[3].Hash {
		t.Errorf("detail = %+v, want a range from snapshots[1] to snapshots[3]", detail)
	}
	if detail.Count != 3 {
		t.Errorf("count = %d, want 3", detail.Count)
	}
	if len(detail.Files) != 2 {
		t.Errorf("files = %+v, want a.txt and b.txt", detail.Files)
	}
	if !strings.Contains(detail.Diff, "+three") || !strings.Contains(detail.Diff, "b.txt") {
		t.Errorf("range diff = %q, want the combined change", detail.Diff)
	}
	if strings.Contains(detail.Diff, "+one") || strings.Contains(detail.Diff, "+two") {
		t.Errorf("range diff includes changes from before the range: %q", detail.Diff)
	}

	scoped, err := recorder.RangeDetail(ctx, snapshots[1].Hash, snapshots[3].Hash, "b.txt")
	if err != nil {
		t.Fatalf("RangeDetail(b.txt): %v", err)
	}
	if len(scoped.Files) != 2 {
		t.Errorf("scoped files = %+v, want the complete list", scoped.Files)
	}
	if !strings.Contains(scoped.Diff, "b.txt") || strings.Contains(scoped.Diff, "a.txt") {
		t.Errorf("scoped range diff = %q, want only b.txt", scoped.Diff)
	}

	// A single selected snapshot is the same range with one change.
	single, err := recorder.RangeDetail(ctx, snapshots[2].Hash, snapshots[2].Hash, "")
	if err != nil {
		t.Fatalf("RangeDetail(single): %v", err)
	}
	if single.Count != 1 {
		t.Errorf("single count = %d, want 1", single.Count)
	}

	// The timeline starts after the initial copy, so its root is the first
	// snapshot that contains an actual change.
	page, err := recorder.Timeline(ctx, 50, 0, "")
	if err != nil {
		t.Fatalf("Timeline: %v", err)
	}
	root := page.Entries[len(page.Entries)-1]
	if root.Hash != snapshots[1].Hash {
		t.Errorf("timeline root = %s, want %s", root.Hash, snapshots[1].Hash)
	}
	fromRoot, err := recorder.RangeDetail(ctx, root.Hash, snapshots[2].Hash, "")
	if err != nil {
		t.Fatalf("RangeDetail(root): %v", err)
	}
	if fromRoot.Count != 2 {
		t.Errorf("root range count = %d, want 2 (root + next snapshot)", fromRoot.Count)
	}
	if !strings.Contains(fromRoot.Diff, "+two") || !strings.Contains(fromRoot.Diff, "+new") {
		t.Errorf("root range diff = %q, want the changes after initialization", fromRoot.Diff)
	}
	if strings.Contains(fromRoot.Diff, "+one") {
		t.Errorf("root range diff includes the initial copy: %q", fromRoot.Diff)
	}

	// Reversed endpoints are not a timeline.
	if _, err := recorder.RangeDetail(ctx, snapshots[3].Hash, snapshots[1].Hash, ""); err == nil {
		t.Error("RangeDetail accepted reversed endpoints")
	}
}

func TestInitializationWindowHidesBurstAndEndsOnEdit(t *testing.T) {
	recorder, worktree := newRevertRecorder(t)
	ctx := t.Context()

	writeFile(t, filepath.Join(worktree, "part1.txt"), "one\n")
	first, err := recorder.Snapshot(ctx)
	if err != nil {
		t.Fatalf("first snapshot: %v", err)
	}
	if !first.Initial {
		t.Fatal("first snapshot is not marked as initialization")
	}

	writeFile(t, filepath.Join(worktree, "part2.txt"), "two\n")
	second, err := recorder.Snapshot(ctx)
	if err != nil {
		t.Fatalf("second snapshot: %v", err)
	}
	if !second.Initial {
		t.Fatal("second addition snapshot is not marked as initialization")
	}
	if !recorder.Initializing() {
		t.Fatal("initialization ended before the worktree was quiet")
	}

	page, err := recorder.Timeline(ctx, 50, 0, "")
	if err != nil {
		t.Fatalf("Timeline during initialization: %v", err)
	}
	if len(page.Entries) != 0 {
		t.Errorf("timeline during initialization = %+v, want no entries", page.Entries)
	}
	if ref := recorder.initRefHash(ctx); ref != second.Hash {
		t.Errorf("init baseline = %q, want the second init snapshot %q", ref, second.Hash)
	}

	writeFile(t, filepath.Join(worktree, "keep.txt"), "real edit\n")
	third, err := recorder.Snapshot(ctx)
	if err != nil {
		t.Fatalf("edit snapshot: %v", err)
	}
	if third.Initial {
		t.Fatal("a tracked modification was still treated as initialization")
	}
	if recorder.Initializing() {
		t.Fatal("initialization is still open after a tracked modification")
	}
	if got, err := recorder.Config(ctx, initConfigDone); err != nil || got != "true" {
		t.Errorf("initDone = %q (%v), want true", got, err)
	}
	if ref := recorder.initRefHash(ctx); ref != second.Hash {
		t.Errorf("init baseline moved to %q, want %q", ref, second.Hash)
	}

	page, err = recorder.Timeline(ctx, 50, 0, "")
	if err != nil {
		t.Fatalf("Timeline after initialization: %v", err)
	}
	if len(page.Entries) != 1 || page.Entries[0].Hash != third.Hash {
		t.Errorf("timeline = %+v, want only the real edit", page.Entries)
	}

	// A new file after the window is normal work, not initialization.
	writeFile(t, filepath.Join(worktree, "later.txt"), "later\n")
	later, err := recorder.Snapshot(ctx)
	if err != nil {
		t.Fatalf("later snapshot: %v", err)
	}
	page, err = recorder.Timeline(ctx, 50, 0, "")
	if err != nil {
		t.Fatalf("Timeline after later snapshot: %v", err)
	}
	if len(page.Entries) != 2 || page.Entries[0].Hash != later.Hash {
		t.Errorf("timeline = %+v, want the later file and the real edit", page.Entries)
	}
}

func TestInitializationQuietCheckCompletes(t *testing.T) {
	recorder, worktree := newRevertRecorder(t)
	ctx := t.Context()

	writeFile(t, filepath.Join(worktree, "part1.txt"), "one\n")
	if _, err := recorder.Snapshot(ctx); err != nil {
		t.Fatalf("first snapshot: %v", err)
	}
	if !recorder.Initializing() {
		t.Fatal("initialization ended before the quiet check")
	}

	if _, err := recorder.Snapshot(ctx); !errors.Is(err, ErrNoChanges) {
		t.Fatalf("quiet snapshot error = %v, want ErrNoChanges", err)
	}
	if recorder.Initializing() {
		t.Fatal("initialization is still open after the quiet check")
	}

	writeFile(t, filepath.Join(worktree, "later.txt"), "later\n")
	later, err := recorder.Snapshot(ctx)
	if err != nil {
		t.Fatalf("later snapshot: %v", err)
	}
	page, err := recorder.Timeline(ctx, 50, 0, "")
	if err != nil {
		t.Fatalf("Timeline: %v", err)
	}
	if len(page.Entries) != 1 || page.Entries[0].Hash != later.Hash {
		t.Errorf("timeline = %+v, want the later file", page.Entries)
	}
}

func TestLegacyInitializationPrefixStaysHidden(t *testing.T) {
	recorder, worktree := newRevertRecorder(t)
	ctx := t.Context()

	writeFile(t, filepath.Join(worktree, "part1.txt"), "one\n")
	if _, err := recorder.Snapshot(ctx); err != nil {
		t.Fatalf("first snapshot: %v", err)
	}
	writeFile(t, filepath.Join(worktree, "part2.txt"), "two\n")
	if _, err := recorder.Snapshot(ctx); err != nil {
		t.Fatalf("second snapshot: %v", err)
	}
	writeFile(t, filepath.Join(worktree, "keep.txt"), "real edit\n")
	edit, err := recorder.Snapshot(ctx)
	if err != nil {
		t.Fatalf("edit snapshot: %v", err)
	}

	// Simulate a store created before the explicit baseline existed: no ref and
	// no init keys. The read-time fallback must hide both addition-only
	// snapshots and stop at the tracked edit.
	mustGit(t, recorder.Placeholder, "update-ref", "-d", initRefName(recorder.Worktree.Dir))
	for _, key := range []string{initConfigAt, initConfigDone, initConfigFirst} {
		mustGit(t, recorder.Placeholder, "config", "--worktree", "--unset", key)
	}

	page, err := recorder.Timeline(ctx, 50, 0, "")
	if err != nil {
		t.Fatalf("Timeline: %v", err)
	}
	if len(page.Entries) != 1 || page.Entries[0].Hash != edit.Hash {
		t.Errorf("legacy timeline = %+v, want only the tracked edit", page.Entries)
	}
}

func TestEmptyArchiveRootDoesNotHideVisibleSnapshots(t *testing.T) {
	recorder, worktree := newRevertRecorder(t)
	ctx := t.Context()

	// A tracked edit closes the initialization window; the added file is a
	// second real change. Both are visible work.
	writeFile(t, filepath.Join(worktree, "keep.txt"), "edit\n")
	edit, err := recorder.Snapshot(ctx)
	if err != nil {
		t.Fatalf("edit snapshot: %v", err)
	}
	writeFile(t, filepath.Join(worktree, "later.txt"), "later\n")
	later, err := recorder.Snapshot(ctx)
	if err != nil {
		t.Fatalf("later snapshot: %v", err)
	}

	// Simulate a store compacted by an older version: the branch begins with an
	// empty archive root, and the initialization ref is gone.
	mustGit(t, recorder.Placeholder, "update-ref", "-d", initRefName(recorder.Worktree.Dir))
	const emptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
	tree := func(hash string) string {
		return strings.TrimSpace(mustGit(t, recorder.Placeholder, "rev-parse", hash+"^{tree}"))
	}
	archive, err := commitTree(ctx, recorder.Placeholder, emptyTree, "",
		edit.CreatedAt, "archive: "+edit.CreatedAt.UTC().Format(time.RFC3339))
	if err != nil {
		t.Fatalf("commit archive root: %v", err)
	}
	editHash, err := commitTree(ctx, recorder.Placeholder, tree(edit.Hash), archive, edit.CreatedAt, edit.Message)
	if err != nil {
		t.Fatalf("rewrite edit snapshot: %v", err)
	}
	laterHash, err := commitTree(ctx, recorder.Placeholder, tree(later.Hash), editHash, later.CreatedAt, later.Message)
	if err != nil {
		t.Fatalf("rewrite later snapshot: %v", err)
	}
	mustGit(t, recorder.Placeholder, "update-ref", "refs/heads/"+recorder.Worktree.HistoryBranch, laterHash)

	page, err := recorder.Timeline(ctx, 50, 0, "")
	if err != nil {
		t.Fatalf("Timeline: %v", err)
	}
	if len(page.Entries) != 3 {
		t.Fatalf("timeline entries = %d, want archive + two visible snapshots", len(page.Entries))
	}
	if page.Entries[len(page.Entries)-1].Kind != "archive" {
		t.Errorf("oldest entry kind = %q, want archive", page.Entries[len(page.Entries)-1].Kind)
	}
	if page.Entries[0].Hash != laterHash || page.Entries[1].Hash != editHash {
		t.Errorf("timeline = %+v, want both visible snapshots", page.Entries)
	}
}

func TestWorktreeDetailCombinesAllVisibleSnapshots(t *testing.T) {
	recorder, worktree := newRevertRecorder(t)
	ctx := t.Context()

	writeFile(t, filepath.Join(worktree, "part1.txt"), "one\n")
	if _, err := recorder.Snapshot(ctx); err != nil {
		t.Fatalf("first init snapshot: %v", err)
	}
	writeFile(t, filepath.Join(worktree, "part2.txt"), "two\n")
	second, err := recorder.Snapshot(ctx)
	if err != nil {
		t.Fatalf("second init snapshot: %v", err)
	}
	if _, err := recorder.Snapshot(ctx); !errors.Is(err, ErrNoChanges) {
		t.Fatalf("quiet snapshot error = %v, want ErrNoChanges", err)
	}

	writeFile(t, filepath.Join(worktree, "keep.txt"), "real edit\n")
	if _, err := recorder.Snapshot(ctx); err != nil {
		t.Fatalf("edit snapshot: %v", err)
	}
	writeFile(t, filepath.Join(worktree, "later.txt"), "later\n")
	later, err := recorder.Snapshot(ctx)
	if err != nil {
		t.Fatalf("later snapshot: %v", err)
	}

	detail, err := recorder.WorktreeDetail(ctx)
	if err != nil {
		t.Fatalf("WorktreeDetail: %v", err)
	}
	if detail.Kind != "all" {
		t.Errorf("kind = %q, want all", detail.Kind)
	}
	if detail.Hash != later.Hash {
		t.Errorf("hash = %q, want newest snapshot %q", detail.Hash, later.Hash)
	}
	if detail.From != second.Hash {
		t.Errorf("from = %q, want the hidden baseline %q", detail.From, second.Hash)
	}
	if detail.Count != 2 {
		t.Errorf("count = %d, want 2 visible snapshots", detail.Count)
	}
	if len(detail.Files) != 2 {
		t.Fatalf("files = %+v, want keep.txt and later.txt", detail.Files)
	}
	for _, file := range detail.Files {
		if file.Path == "part1.txt" || file.Path == "part2.txt" {
			t.Errorf("initialization file leaked into the worktree diff: %+v", file)
		}
	}
	if !strings.Contains(detail.Diff, "+real edit") || !strings.Contains(detail.Diff, "+later") {
		t.Errorf("diff does not contain both visible changes:\n%s", detail.Diff)
	}

	if _, err := recorder.WorktreeDetail(ctx, "part1.txt"); !errors.Is(err, ErrFileNotInSnapshot) {
		t.Errorf("WorktreeDetail(part1.txt) error = %v, want ErrFileNotInSnapshot", err)
	}
	scoped, err := recorder.WorktreeDetail(ctx, "later.txt")
	if err != nil {
		t.Fatalf("WorktreeDetail(later.txt): %v", err)
	}
	if scoped.File != "later.txt" {
		t.Errorf("scoped file = %q, want later.txt", scoped.File)
	}
	if strings.Contains(scoped.Diff, "keep.txt") || !strings.Contains(scoped.Diff, "later.txt") {
		t.Errorf("scoped diff does not only contain later.txt:\n%s", scoped.Diff)
	}

	// HEAD is resolved per request, so a new snapshot is part of the next view.
	writeFile(t, filepath.Join(worktree, "newer.txt"), "newer\n")
	newer, err := recorder.Snapshot(ctx)
	if err != nil {
		t.Fatalf("newer snapshot: %v", err)
	}
	detail, err = recorder.WorktreeDetail(ctx)
	if err != nil {
		t.Fatalf("WorktreeDetail after newer snapshot: %v", err)
	}
	if detail.Hash != newer.Hash || detail.Count != 3 {
		t.Errorf("live detail = hash %q count %d, want %q/3", detail.Hash, detail.Count, newer.Hash)
	}
}
