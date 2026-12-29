package app

import (
	"os"
	"testing"

	"github.com/TheFranconianCoder/tachograph/internal/paths"
)

func TestWindowStateRoundTrip(t *testing.T) {
	t.Setenv("TACHOGRAPH_STATE_DIR", t.TempDir())

	if got := loadWindowState(); got.Maximized {
		t.Fatal("expected unmaximized default state")
	}
	if err := saveWindowState(windowState{Maximized: true}); err != nil {
		t.Fatalf("save maximized state: %v", err)
	}
	if got := loadWindowState(); !got.Maximized {
		t.Fatal("expected maximized state to round-trip")
	}
	if err := saveWindowState(windowState{Maximized: false}); err != nil {
		t.Fatalf("save windowed state: %v", err)
	}
	if got := loadWindowState(); got.Maximized {
		t.Fatal("expected windowed state to round-trip")
	}
}

func TestWindowStateTrackerPersistsOnlyChanges(t *testing.T) {
	var saved []bool
	tracker := &windowStateTracker{
		maximized: true,
		save: func(maximized bool) error {
			saved = append(saved, maximized)

			return nil
		},
	}

	tracker.set(true)
	if len(saved) != 0 {
		t.Fatalf("unchanged restored state should not be written, got %v", saved)
	}
	tracker.set(false)
	tracker.set(false)
	tracker.set(true)
	if len(saved) != 2 || saved[0] || !saved[1] {
		t.Fatalf("expected transitions false, true; got %v", saved)
	}
}

func TestLoadWindowStateIgnoresInvalidFile(t *testing.T) {
	t.Setenv("TACHOGRAPH_STATE_DIR", t.TempDir())
	if err := os.WriteFile(paths.WindowStateFile(), []byte("{"), 0o600); err != nil {
		t.Fatalf("write invalid state: %v", err)
	}
	if got := loadWindowState(); got.Maximized {
		t.Fatal("invalid state should fall back to windowed mode")
	}
}
