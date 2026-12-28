package paths

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReopenMarkerLifecycle(t *testing.T) {
	state := t.TempDir()
	t.Setenv("TACHOGRAPH_STATE_DIR", state)
	if got := UpdateStateFile(); got != filepath.Join(state, "updates.json") {
		t.Fatalf("UpdateStateFile = %q", got)
	}
	if ConsumeReopenMarker() {
		t.Fatal("marker must not exist initially")
	}
	if err := WriteReopenMarker(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ReopenMarkerFile()); err != nil {
		t.Fatalf("marker file missing: %v", err)
	}
	if !ConsumeReopenMarker() {
		t.Fatal("marker was not consumed")
	}
	if ConsumeReopenMarker() {
		t.Fatal("marker should be removed after consuming")
	}
	if err := WriteReopenMarker(); err != nil {
		t.Fatal(err)
	}
	ClearReopenMarker()
	if ConsumeReopenMarker() {
		t.Fatal("marker should be removed after clearing")
	}
}
