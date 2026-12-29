// Package paths resolves Tachograph's per-user state files.
package paths

import (
	"os"
	"path/filepath"
	"runtime"
)

// StateDir returns the directory for Tachograph's runtime state.
func StateDir() string {
	if dir := os.Getenv("TACHOGRAPH_STATE_DIR"); dir != "" {
		return dir
	}
	if dir := os.Getenv("XDG_STATE_HOME"); dir != "" {
		return filepath.Join(dir, "tachograph")
	}
	if runtime.GOOS == "windows" {
		if base, err := os.UserCacheDir(); err == nil {
			return filepath.Join(base, "tachograph")
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".", ".local", "state", "tachograph")
	}

	return filepath.Join(home, ".local", "state", "tachograph")
}

// LogFile returns the log file written when the Linux tray is detached from
// a terminal.
func LogFile() string {
	return filepath.Join(StateDir(), "tachograph.log")
}

// UpdateStateFile returns the JSON file that caches update checks.
func UpdateStateFile() string {
	return filepath.Join(StateDir(), "updates.json")
}

// WindowStateFile returns the JSON file that remembers the window state.
func WindowStateFile() string {
	return filepath.Join(StateDir(), "window.json")
}

// ReopenMarkerFile returns the marker consumed by a freshly swapped update so
// the relaunched tray reopens the GUI that initiated the update.
func ReopenMarkerFile() string {
	return filepath.Join(StateDir(), "reopen-gui-after-update")
}

// WriteReopenMarker records that the next tray start should open the GUI.
func WriteReopenMarker() error {
	path := ReopenMarkerFile()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}

	return os.WriteFile(path, []byte("1\n"), 0o600)
}

// ConsumeReopenMarker removes and reports the reopen marker.
func ConsumeReopenMarker() bool {
	path := ReopenMarkerFile()
	if _, err := os.Stat(path); err != nil {
		return false
	}
	//nolint:errcheck // best-effort removal of the marker
	_ = os.Remove(path)

	return true
}

// ClearReopenMarker removes the reopen marker after a failed update restart.
func ClearReopenMarker() {
	//nolint:errcheck // best-effort removal of the marker
	_ = os.Remove(ReopenMarkerFile())
}
