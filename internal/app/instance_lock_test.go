package app

import (
	"errors"
	"net"
	"path/filepath"
	"testing"
	"time"
)

func TestInstanceLockIsExclusiveAndReusable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.sock.lock")
	first, err := acquireInstanceLock(path)
	if err != nil {
		t.Fatalf("first lock: %v", err)
	}
	if second, err := acquireInstanceLock(path); err == nil {
		second.release()
		t.Fatal("second lock succeeded while the first was held")
	} else if !errors.Is(err, errInstanceLocked) {
		t.Fatalf("second lock error = %v, want errInstanceLocked", err)
	}
	first.release()

	third, err := acquireInstanceLock(path)
	if err != nil {
		t.Fatalf("lock after release: %v", err)
	}
	third.release()
}

func TestSocketAcceptsOnlyLiveListener(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.sock")
	dialer := net.Dialer{Timeout: 50 * time.Millisecond}
	if conn, err := dialer.DialContext(t.Context(), "unix", path); err == nil {
		_ = conn.Close()
		t.Fatal("missing socket unexpectedly accepted")
	}
	var listenConfig net.ListenConfig
	ln, err := listenConfig.Listen(t.Context(), "unix", path)
	if err != nil {
		t.Skipf("unix sockets unavailable: %v", err)
	}
	defer ln.Close()
	if !socketAccepts(path) {
		t.Fatal("live socket was not detected")
	}
	_ = ln.Close()
	if socketAccepts(path) {
		t.Fatal("closed socket was reported live")
	}
}
