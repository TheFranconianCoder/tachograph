//go:build !windows

package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// errInstanceLocked means another process holds the instance lock.
var errInstanceLocked = errors.New("another tachograph instance is already running")

// instanceLock is an exclusive, non-blocking advisory lock held for the life
// of the process. The file stays behind: unlinking a lock file lets a third
// process create and lock a new inode while the old owner still holds one.
type instanceLock struct {
	file *os.File
}

func acquireInstanceLock(path string) (*instanceLock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create lock directory: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open lock: %w", err)
	}
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		//nolint:errcheck // closing the lock file after a failure has no recovery path
		_ = file.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, errInstanceLocked
		}

		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	if err := file.Truncate(0); err != nil {
		//nolint:errcheck // rollback after a failed write
		_ = unix.Flock(int(file.Fd()), unix.LOCK_UN)
		//nolint:errcheck // closing the lock file after a failure has no recovery path
		_ = file.Close()

		return nil, fmt.Errorf("write lock: %w", err)
	}
	if _, err := fmt.Fprintf(file, "%d\n", os.Getpid()); err != nil {
		//nolint:errcheck // rollback after a failed write
		_ = unix.Flock(int(file.Fd()), unix.LOCK_UN)
		//nolint:errcheck // closing the lock file after a failure has no recovery path
		_ = file.Close()

		return nil, fmt.Errorf("write lock: %w", err)
	}

	return &instanceLock{file: file}, nil
}

func (l *instanceLock) release() {
	if l == nil || l.file == nil {
		return
	}
	//nolint:errcheck // best-effort release during shutdown
	_ = unix.Flock(int(l.file.Fd()), unix.LOCK_UN)
	//nolint:errcheck // best-effort release during shutdown
	_ = l.file.Close()
	l.file = nil
}
