//go:build linux

package desktop

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// EnsureDesktopEntry writes the XDG icon and application entry used by the
// GNOME dash, app switchers and docks. It is idempotent and refreshes both
// files when their contents change.
func EnsureDesktopEntry(appID, name, comment string, icon []byte, execPath string) error {
	if strings.TrimSpace(appID) == "" || len(icon) == 0 {
		return nil
	}
	if strings.TrimSpace(execPath) == "" {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		execPath = exe
	}
	exe, err := filepath.Abs(execPath)
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}

	base, err := dataHome()
	if err != nil {
		return err
	}
	iconPath := filepath.Join(base, "icons", "hicolor", "512x512", "apps", appID+".png")
	if err := writeIfChanged(iconPath, icon, 0o644); err != nil {
		return err
	}

	entry := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=%s
Comment=%s
Exec=%s
Icon=%s
Terminal=false
Categories=Development;Utility;
StartupNotify=false
StartupWMClass=%s
`, name, comment, quoteExec(exe), iconPath, appID)
	desktopPath := filepath.Join(base, "applications", appID+".desktop")

	return writeIfChanged(desktopPath, []byte(entry), 0o644)
}

// IconPath returns the per-user hicolor icon path for appID.
func IconPath(appID string) string {
	base, err := dataHome()
	if err != nil {
		return ""
	}

	return filepath.Join(base, "icons", "hicolor", "512x512", "apps", appID+".png")
}

func dataHome() (string, error) {
	if base := os.Getenv("XDG_DATA_HOME"); base != "" {
		return base, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(home, ".local", "share"), nil
}

func quoteExec(path string) string {
	if !strings.ContainsAny(path, " \t\n\"'\\><~|&;$*?#()`") {
		return path
	}
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range path {
		switch r {
		case '\\', '"', '`', '$':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	b.WriteByte('"')

	return b.String()
}

func writeIfChanged(path string, content []byte, mode os.FileMode) error {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, content) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tachograph-desktop-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	//nolint:errcheck // best-effort cleanup of a temp file
	defer func() { _ = os.Remove(tmpName) }()
	if err := tmp.Chmod(mode); err != nil {
		//nolint:errcheck // already handling a write or chmod failure
		_ = tmp.Close()

		return err
	}
	if _, err := tmp.Write(content); err != nil {
		//nolint:errcheck // already handling a write or chmod failure
		_ = tmp.Close()

		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	return os.Rename(tmpName, path)
}
