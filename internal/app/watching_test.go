package app

import (
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/TheFranconianCoder/tachograph/internal/history"
	"github.com/TheFranconianCoder/tachograph/internal/recorder"
)

func TestRecordRecorderEventKeepsNewestEntryPerWorktree(t *testing.T) {
	stats := &history.ChangeStats{Files: 1, Added: 2, Deleted: 1}
	a := &App{activity: make(map[string]activityEntry)}
	base := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)

	a.recordRecorderEvent(recorder.Event{Time: base, Path: "/a", Kind: "snapshot", Stats: stats})
	a.recordRecorderEvent(recorder.Event{Time: base.Add(time.Minute), Path: "/b", Kind: "snapshot"})
	a.recordRecorderEvent(recorder.Event{Time: base.Add(2 * time.Minute), Path: "/a", Kind: "error"})

	if len(a.activity) != 2 {
		t.Fatalf("activity entries = %d, want 2 (one per worktree)", len(a.activity))
	}
	got := a.activity["/a"]
	if got.Time != base.Add(2*time.Minute).Format(time.RFC3339) {
		t.Errorf("newest entry time = %s, want the later error event", got.Time)
	}
	if got.Stats != nil {
		t.Errorf("newest entry stats = %+v, want nil", got.Stats)
	}
	if a.activity["/b"].Path != "/b" {
		t.Errorf("second entry = %+v, want /b", a.activity["/b"])
	}

	// A late event from an older snapshot must not roll the worktree back to
	// the penultimate value.
	latest := &history.ChangeStats{Files: 2, Added: 5, Deleted: 1}
	a.recordRecorderEvent(recorder.Event{Time: base.Add(3 * time.Minute), Path: "/a", Kind: "snapshot", Stats: latest})
	a.recordRecorderEvent(recorder.Event{Time: base.Add(3*time.Minute - time.Second), Path: "/a", Kind: "snapshot", Stats: stats})
	got = a.activity["/a"]
	if got.Time != base.Add(3*time.Minute).Format(time.RFC3339) || got.Stats != latest {
		t.Errorf("activity after stale event = %+v, want the newest snapshot stats", got)
	}

	// Sub-second precision matters when checkpoints and the following snapshot
	// share the same RFC3339 second.
	first := base.Add(4 * time.Minute)
	second := first.Add(200 * time.Millisecond)
	a.recordRecorderEvent(recorder.Event{Time: first, Path: "/b", Kind: "snapshot", Stats: stats})
	a.recordRecorderEvent(recorder.Event{Time: second, Path: "/b", Kind: "snapshot", Stats: latest})
	stale := second.Add(-100 * time.Millisecond)
	a.recordRecorderEvent(recorder.Event{Time: stale, Path: "/b", Kind: "snapshot", Stats: stats})
	if a.activity["/b"].Stats != latest {
		t.Errorf("same-second stale event replaced the newer entry: %+v", a.activity["/b"])
	}
}

func TestActivityStateRoundTrip(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	statePath := activityStatePath()
	if statePath == "" {
		t.Fatal("activityStatePath returned an empty path")
	}

	now := time.Now().UTC().Truncate(time.Second)
	a := &App{
		log:        discardAppLogger(),
		statePath:  statePath,
		lastActive: map[string]time.Time{"/worktree": now},
		activity: map[string]activityEntry{
			"/worktree": {
				Time:  now.Format(time.RFC3339),
				Path:  "/worktree",
				Stats: &history.ChangeStats{Files: 1, Added: 3, Deleted: 2},
			},
		},
		stateDirty: true,
	}
	a.saveActivityState()

	loadedLastActive, loadedActivity := loadActivityState(a.log)
	got, ok := loadedLastActive["/worktree"]
	if !ok {
		t.Fatalf("loaded activity = %v, missing /worktree", loadedLastActive)
	}
	if !got.Equal(now) {
		t.Errorf("loaded time = %s, want %s", got, now)
	}
	if len(loadedActivity) != 1 || loadedActivity[0].Stats == nil ||
		loadedActivity[0].Stats.Added != 3 || loadedActivity[0].Stats.Deleted != 2 {
		t.Errorf("loaded entries = %+v, want the diffstats", loadedActivity)
	}
}

func TestLoadActivityStateDropsOldStats(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	path := activityStatePath()
	if path == "" {
		t.Fatal("activityStatePath returned an empty path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	stored := activityState{
		Version: 2,
		Activity: []activityEntry{{
			Time:  time.Now().UTC().Format(time.RFC3339),
			Path:  "/worktree",
			Stats: &history.ChangeStats{Files: 1, Added: 1},
		}},
	}
	data, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	_, activity := loadActivityState(discardAppLogger())
	if len(activity) != 1 {
		t.Fatalf("loaded activity = %+v, want one entry", activity)
	}
	if activity[0].Stats != nil {
		t.Errorf("loaded stats = %+v, want them cleared", activity[0].Stats)
	}
}

func TestGroupActiveUsesActivityAndGrace(t *testing.T) {
	now := time.Now()
	a := &App{
		hibernateAfter: 5 * time.Minute,
		lastActive:     map[string]time.Time{"/a": now.Add(-10 * time.Minute)},
	}
	group := &watchGroup{paths: []string{"/a"}}

	if a.groupActiveLocked(group, now) {
		t.Fatal("a group idle for ten minutes must not be active")
	}

	group.graceUntil = now.Add(time.Minute)
	if !a.groupActiveLocked(group, now) {
		t.Fatal("the startup grace must keep the group active")
	}

	a.lastActive["/a"] = now.Add(-time.Minute)
	if !a.groupActiveLocked(group, now) {
		t.Fatal("a recent snapshot must keep the group active")
	}
}

func discardAppLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}
