package portier

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRegisterArgsDirect(t *testing.T) {
	args, err := registerArgs(RegisterConfig{
		Config: "/tmp/tachograph/config.yaml",
		Name:   "tachograph",
		Mode:   "eager",
		Exe:    "/bin/tachograph",
		Open:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(args, "--command") || !slices.Contains(args, "/bin/tachograph") {
		t.Fatalf("args = %#v", args)
	}
	if slices.Contains(args, "--mise") {
		t.Fatalf("direct registration used mise: %#v", args)
	}
	if !slices.Contains(args, "--arg=app") || !slices.Contains(args, "--arg=--config") || !slices.Contains(args, "--arg=/tmp/tachograph/config.yaml") {
		t.Fatalf("app/config arguments missing: %#v", args)
	}
}

func TestRegisterArgsMise(t *testing.T) {
	args, err := registerArgs(RegisterConfig{
		Config:   "/tmp/tachograph/config.yaml",
		Name:     "tachograph",
		Mode:     "lazy",
		Mise:     true,
		MiseTool: "tacho",
		MiseDir:  "/project",
		MiseBin:  "/bin/mise",
		Open:     false,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--mise", "--mise-tool", "tacho", "--mise-dir", "/project", "--mise-bin", "/bin/mise", "--open=false"} {
		if !slices.Contains(args, want) {
			t.Fatalf("args missing %q: %#v", want, args)
		}
	}
}

func TestStateRoundTrip(t *testing.T) {
	dir := t.TempDir()
	config := dir + "/config.yaml"
	want := State{Name: "tachograph", Origin: "http://127.0.0.1:41001", RegisteredAt: time.Now().UTC().Truncate(time.Second)}
	if err := WriteState(config, want); err != nil {
		t.Fatal(err)
	}
	got, err := ReadState(config)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != want.Name || got.Origin != want.Origin {
		t.Fatalf("state = %+v", got)
	}
	if StatePath(config) != dir+"/portier.json" {
		t.Fatalf("state path = %q", StatePath(config))
	}
	info, err := os.Stat(StatePath(config))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("state mode = %o", info.Mode().Perm())
	}
	if err := RemoveState(config); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadState(config); !os.IsNotExist(err) {
		t.Fatalf("read after remove: %v", err)
	}
}

func TestRegisterArgsDefaultsToEager(t *testing.T) {
	args, err := registerArgs(RegisterConfig{
		Config: "/tmp/tachograph/config.yaml",
		Exe:    "/bin/tachograph",
		Open:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, arg := range args {
		if arg == "--mode" && i+1 < len(args) {
			if args[i+1] != DefaultMode {
				t.Fatalf("default mode = %q, want %q", args[i+1], DefaultMode)
			}
			return
		}
	}
	t.Fatalf("args has no --mode: %#v", args)
}

func TestRegisterKeepsPointerWhenTheAppIsNotReady(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stub")
	}
	dir := t.TempDir()
	stub := filepath.Join(dir, "portier")
	script := `#!/bin/sh
case "$1" in
  register) echo "app registered but not ready" >&2; exit 1 ;;
  status) echo '{"name":"tachograph","origin":"127.0.0.1:40000","state":"failed","last_error":"not ready within 30s"}'; exit 0 ;;
esac
exit 1
`
	if err := os.WriteFile(stub, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	configPath := filepath.Join(t.TempDir(), "config.yaml")
	_, state, err := Register(context.Background(), RegisterConfig{Config: configPath, Exe: "/bin/tachograph"})
	if err == nil || !strings.Contains(err.Error(), "not ready") {
		t.Fatalf("err = %v, want the daemon's readiness error", err)
	}
	if state.Origin != "127.0.0.1:40000" {
		t.Fatalf("state = %+v", state)
	}
	got, readErr := ReadState(configPath)
	if readErr != nil {
		t.Fatalf("ReadState: %v", readErr)
	}
	if got.Origin != state.Origin || got.Name != "tachograph" {
		t.Fatalf("pointer = %+v", got)
	}
}
