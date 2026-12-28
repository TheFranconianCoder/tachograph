// Package snapshotgate separates history snapshots from Git operations that
// mutate a worktree. The recorder takes a read lock; stage, commit, pull and
// squash take the write lock, so a snapshot never observes a half-finished
// index or checkout.
package snapshotgate

import (
	"path/filepath"
	"sync"
)

// Gate owns one read/write lock per worktree path.
type Gate struct {
	mu    sync.Mutex
	locks map[string]*sync.RWMutex
}

// New creates an empty gate.
func New() *Gate {
	return &Gate{locks: make(map[string]*sync.RWMutex)}
}

// Read runs fn while holding the worktree's read lock. Recorder snapshots use
// it; any number of snapshots may run in parallel.
func (g *Gate) Read(path string, fn func() error) error {
	if g == nil {
		return fn()
	}
	lock := g.lock(path)
	lock.RLock()
	defer lock.RUnlock()

	return fn()
}

// Write runs fn while holding the worktree's write lock. Mutating Git
// operations use it and exclude every snapshot for the same path.
func (g *Gate) Write(path string, fn func() error) error {
	if g == nil {
		return fn()
	}
	lock := g.lock(path)
	lock.Lock()
	defer lock.Unlock()

	return fn()
}

func (g *Gate) lock(path string) *sync.RWMutex {
	key := filepath.Clean(path)
	g.mu.Lock()
	defer g.mu.Unlock()
	lock, ok := g.locks[key]
	if !ok {
		lock = &sync.RWMutex{}
		g.locks[key] = lock
	}

	return lock
}
