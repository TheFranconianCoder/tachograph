package shellenv

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeShell(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shell")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestResolveUsesTheLastPath(t *testing.T) {
	shell := writeShell(t, `echo "welcome to the shell"
echo "PATH=/stale/bin"
echo "PATH=/opt/tools/bin:/usr/bin"`)
	t.Setenv("SHELL", shell)
	t.Setenv("TK_TEST_SHELL_ENV", "")

	got, ok := resolve("TK_TEST_SHELL_ENV", 2*time.Second)
	if !ok {
		t.Fatal("resolve reported no path")
	}
	if want := "/opt/tools/bin:/usr/bin"; got != want {
		t.Fatalf("resolve = %q, want %q", got, want)
	}
}

func TestResolveAcceptsAUsableEnvironmentFromAFailingShell(t *testing.T) {
	shell := writeShell(t, `echo "PATH=/opt/tools/bin:/usr/bin"
exit 3`)
	t.Setenv("SHELL", shell)
	t.Setenv("TK_TEST_SHELL_ENV", "")

	got, ok := resolve("TK_TEST_SHELL_ENV", 2*time.Second)
	if !ok || got != "/opt/tools/bin:/usr/bin" {
		t.Fatalf("resolve = %q, %v; want the exported PATH despite the exit status", got, ok)
	}
}

func TestResolveKeepsTheInheritedPathWhenDisabled(t *testing.T) {
	ran := filepath.Join(t.TempDir(), "ran")
	shell := writeShell(t, "touch "+ran+`
echo "PATH=/opt/tools/bin:/usr/bin"`)
	t.Setenv("SHELL", shell)
	t.Setenv("TK_TEST_SHELL_ENV", "off")

	if got, ok := resolve("TK_TEST_SHELL_ENV", 2*time.Second); ok {
		t.Fatalf("resolve = %q, true; want disabled", got)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("the shell ran although the lookup was disabled")
	}
}

func TestResolveWithoutOutput(t *testing.T) {
	shell := writeShell(t, `exit 0`)
	t.Setenv("SHELL", shell)
	t.Setenv("TK_TEST_SHELL_ENV", "")

	if got, ok := resolve("TK_TEST_SHELL_ENV", 2*time.Second); ok {
		t.Fatalf("resolve = %q, true; want no path", got)
	}
}

func TestResolveTimesOut(t *testing.T) {
	shell := writeShell(t, `sleep 5`)
	t.Setenv("SHELL", shell)
	t.Setenv("TK_TEST_SHELL_ENV", "")

	started := time.Now()
	if got, ok := resolve("TK_TEST_SHELL_ENV", 100*time.Millisecond); ok {
		t.Fatalf("resolve = %q, true; want a timeout", got)
	}
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Fatalf("resolve took %s; the timeout did not bound the shell", elapsed)
	}
}

func TestLastPath(t *testing.T) {
	tests := []struct {
		name string
		out  string
		want string
	}{
		{name: "empty", out: "", want: ""},
		{name: "single", out: "PATH=/a:/b\n", want: "/a:/b"},
		{name: "last wins", out: "banner\nPATH=/stale\nPATH=/fresh\n", want: "/fresh"},
		{name: "skip empty", out: "PATH=\nPATH=/ok\n", want: "/ok"},
		{name: "skip relative only", out: "PATH=bare\n", want: ""},
		{name: "carriage return", out: "PATH=/a\r\n", want: "/a"},
		{name: "no path", out: "FOO=bar\n", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := lastPath(tt.out); got != tt.want {
				t.Fatalf("lastPath(%q) = %q, want %q", tt.out, got, tt.want)
			}
		})
	}
}

func TestDisabled(t *testing.T) {
	for _, value := range []string{"0", "false", "NO", "Off", " 0 "} {
		if !disabled(value) {
			t.Errorf("disabled(%q) = false, want true", value)
		}
	}
	for _, value := range []string{"", "1", "true", "yes", "on"} {
		if disabled(value) {
			t.Errorf("disabled(%q) = true, want false", value)
		}
	}
}
