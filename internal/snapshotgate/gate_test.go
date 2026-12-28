package snapshotgate

import (
	"sync"
	"testing"
	"time"
)

func TestWriteExcludesRead(t *testing.T) {
	gate := New()
	started := make(chan struct{})
	release := make(chan struct{})

	var writes sync.WaitGroup
	writes.Add(1)
	go func() {
		defer writes.Done()
		_ = gate.Write("/worktree", func() error {
			close(started)
			<-release

			return nil
		})
	}()
	<-started

	read := make(chan struct{})
	go func() {
		_ = gate.Read("/worktree", func() error {
			close(read)

			return nil
		})
	}()

	select {
	case <-read:
		t.Fatal("read lock was granted while the write lock was held")
	case <-time.After(50 * time.Millisecond):
	}

	close(release)
	writes.Wait()
	select {
	case <-read:
	case <-time.After(time.Second):
		t.Fatal("read lock was not granted after the write lock was released")
	}
}

func TestDifferentPathsDoNotBlock(t *testing.T) {
	gate := New()
	started := make(chan struct{})
	release := make(chan struct{})
	go func() {
		_ = gate.Write("/one", func() error {
			close(started)
			<-release

			return nil
		})
	}()
	<-started

	done := make(chan struct{})
	go func() {
		_ = gate.Write("/two", func() error { return nil })
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("unrelated worktree was blocked")
	}
	close(release)
}
