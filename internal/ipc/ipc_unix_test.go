//go:build linux || darwin

package ipc

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRequestOpenAndListen(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	if err := RequestOpen(); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("RequestOpen without listener = %v, want ErrNotRunning", err)
	}
	if Running() {
		t.Fatal("Running without listener = true")
	}
	server, err := Listen()
	if err != nil {
		t.Fatal(err)
	}
	if !Running() {
		t.Fatal("Running with listener = false")
	}
	opened := make(chan struct{}, 1)
	go server.Serve(func() { opened <- struct{}{} })

	if err := RequestOpen(); err != nil {
		t.Fatalf("RequestOpen: %v", err)
	}
	select {
	case <-opened:
	case <-time.After(2 * time.Second):
		t.Fatal("tray open callback was not invoked")
	}
	if _, err := Listen(); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("Listen while running = %v, want ErrAlreadyRunning", err)
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	if err := RequestOpen(); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("RequestOpen after close = %v, want ErrNotRunning", err)
	}
}

func TestListenReplacesStaleSocket(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	path, err := endpoint()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	var lc net.ListenConfig
	stale, err := lc.Listen(context.Background(), "unix", path)
	if err != nil {
		t.Fatal(err)
	}
	if unixListener, ok := stale.(*net.UnixListener); ok {
		unixListener.SetUnlinkOnClose(false)
	}
	if err := stale.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("stale socket missing: %v", err)
	}
	server, err := Listen()
	if err != nil {
		t.Fatalf("Listen over stale socket: %v", err)
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
}
