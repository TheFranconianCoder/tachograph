//go:build linux

package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureDesktopEntryWritesIconAndLauncher(t *testing.T) {
	dataHome := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dataHome)
	icon := []byte("png-icon")
	exe := filepath.Join(t.TempDir(), "bin", "tachograph with space")
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	const appID = "io.github.thefranconiancoder.tachograph"
	if err := EnsureDesktopEntry(appID, "Tachograph", "Local history recorder", icon, exe); err != nil {
		t.Fatal(err)
	}
	iconBlob, err := os.ReadFile(filepath.Join(dataHome, "icons", "hicolor", "512x512", "apps", appID+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if string(iconBlob) != string(icon) {
		t.Fatalf("icon = %q", iconBlob)
	}
	desktopBlob, err := os.ReadFile(filepath.Join(dataHome, "applications", appID+".desktop"))
	if err != nil {
		t.Fatal(err)
	}
	desktop := string(desktopBlob)
	for _, want := range []string{
		"Name=Tachograph",
		"StartupWMClass=" + appID,
		"Icon=" + filepath.Join(dataHome, "icons", "hicolor", "512x512", "apps", appID+".png"),
	} {
		if !strings.Contains(desktop, want) {
			t.Fatalf("desktop entry missing %q:\n%s", want, desktop)
		}
	}
	if !strings.Contains(desktop, `Exec="`) {
		t.Fatalf("exec path with spaces was not quoted:\n%s", desktop)
	}
	if err := EnsureDesktopEntry(appID, "Tachograph", "Local history recorder", icon, exe); err != nil {
		t.Fatal(err)
	}
}
