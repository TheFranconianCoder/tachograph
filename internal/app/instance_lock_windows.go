//go:build windows

package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// errInstanceLocked means another process holds the instance lock.
var errInstanceLocked = errors.New("another tachograph instance is already running")

// instanceLock holds an exclusive lock on a byte range for the life of the
// process. The file is left in place so every starter locks the same inode.
type instanceLock struct {
	file       *os.File
	overlapped windows.Overlapped
}

func acquireInstanceLock(path string) (*instanceLock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create lock directory: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open lock: %w", err)
	}
	lock := &instanceLock{file: file}
	flags := uint32(windows.LOCKFILE_EXCLUSIVE_LOCK | windows.LOCKFILE_FAIL_IMMEDIATELY)
	if err := windows.LockFileEx(windows.Handle(file.Fd()), flags, 0, 1, 0, &lock.overlapped); err != nil {
		//nolint:errcheck // closing the lock file after a failure has no recovery path
		_ = file.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, errInstanceLocked
		}
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	if err := file.Truncate(0); err != nil {
		lock.release()
		return nil, fmt.Errorf("write lock: %w", err)
	}
	if _, err := fmt.Fprintf(file, "%d\n", os.Getpid()); err != nil {
		lock.release()
		return nil, fmt.Errorf("write lock: %w", err)
	}
	return lock, nil
}

func (l *instanceLock) release() {
	if l == nil || l.file == nil {
		return
	}
	//nolint:errcheck // best-effort release during shutdown
	_ = windows.UnlockFileEx(windows.Handle(l.file.Fd()), 0, 1, 0, &l.overlapped)
	//nolint:errcheck // best-effort release during shutdown
	_ = l.file.Close()
	l.file = nil
}
