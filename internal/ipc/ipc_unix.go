//go:build linux || darwin

package ipc

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
)

const maxUnixSocketPath = 100

func endpoint() (string, error) {
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		path := filepath.Join(dir, "tachograph.sock")
		if len(path) <= maxUnixSocketPath {
			return path, nil
		}
	}
	if runtime.GOOS == "darwin" {
		if cache, err := os.UserCacheDir(); err == nil && cache != "" {
			path := filepath.Join(cache, "tachograph", "ipc.sock")
			if len(path) <= maxUnixSocketPath {
				return path, nil
			}
		}

		return filepath.Join(os.TempDir(), "tachograph.sock"), nil
	}

	return filepath.Join(os.TempDir(), fmt.Sprintf("tachograph-%d.sock", os.Getuid())), nil
}

func dial(timeout time.Duration) (net.Conn, error) {
	path, err := endpoint()
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if err := validateSocket(info, path); err != nil {
		return nil, err
	}

	return dialUnix(path, timeout)
}

func listen() (net.Listener, func(), error) {
	path, err := endpoint()
	if err != nil {
		return nil, nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, nil, fmt.Errorf("create ipc directory: %w", err)
	}
	if info, err := os.Lstat(path); err == nil {
		if err := validateSocket(info, path); err != nil {
			return nil, nil, err
		}
		if conn, dialErr := dialUnix(path, 250*time.Millisecond); dialErr == nil {
			//nolint:errcheck // closing the probe connection has no recovery path
			_ = conn.Close()

			return nil, nil, ErrAlreadyRunning
		}
		if err := os.Remove(path); err != nil {
			return nil, nil, fmt.Errorf("remove stale ipc socket: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "unix", path)
	if err != nil {
		if errors.Is(err, syscall.EADDRINUSE) {
			return nil, nil, ErrAlreadyRunning
		}

		return nil, nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		//nolint:errcheck // rollback after chmod failure
		_ = ln.Close()
		//nolint:errcheck // rollback after chmod failure
		_ = os.Remove(path)

		return nil, nil, err
	}
	cleanup := func() {
		//nolint:errcheck // best-effort cleanup of the socket path
		_ = os.Remove(path)
	}

	return ln, cleanup, nil
}

func validateSocket(info os.FileInfo, path string) error {
	if info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("ipc endpoint %s exists and is not a socket", path)
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return fmt.Errorf("ipc endpoint %s is owned by another user", path)
	}

	return nil
}

func dialUnix(path string, timeout time.Duration) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var dialer net.Dialer

	return dialer.DialContext(ctx, "unix", path)
}
