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
