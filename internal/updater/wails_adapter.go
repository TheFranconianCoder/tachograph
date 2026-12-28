package updater

import (
	"context"
	"errors"
	"sync"

	wailsup "github.com/wailsapp/wails/v3/pkg/updater"
)

// ErrNotConfigured is returned when the Wails updater could not be initialized.
var ErrNotConfigured = errors.New("tachograph updater is not configured")

// WailsAdapter binds an initialized Wails updater after GUI startup.
type WailsAdapter struct {
	mu    sync.RWMutex
	inner *wailsup.Updater
}

// NewWailsAdapter creates an unbound updater adapter.
func NewWailsAdapter() *WailsAdapter {
	return &WailsAdapter{}
}

// Set binds the Wails updater once the Wails GUI initialized it.
func (a *WailsAdapter) Set(inner *wailsup.Updater) {
	a.mu.Lock()
	a.inner = inner
	a.mu.Unlock()
}

func (a *WailsAdapter) current() *wailsup.Updater {
	a.mu.RLock()
	defer a.mu.RUnlock()

	return a.inner
}

// Check asks Wails' updater for an available Tachograph release.
func (a *WailsAdapter) Check(ctx context.Context) (*SelfRelease, error) {
	inner := a.current()
	if inner == nil {
		return nil, ErrNotConfigured
	}
	release, err := inner.Check(ctx)
	if err != nil {
		return nil, err
	}
	if release == nil {
		return nil, nil
	}

	return &SelfRelease{Version: release.Version}, nil
}

// DownloadAndInstall stages and installs the available release.
func (a *WailsAdapter) DownloadAndInstall(ctx context.Context) error {
	inner := a.current()
	if inner == nil {
		return ErrNotConfigured
	}

	return inner.DownloadAndInstall(ctx)
}

// Restart hands the staged payload to the updater helper and quits.
func (a *WailsAdapter) Restart(ctx context.Context) error {
	inner := a.current()
	if inner == nil {
		return ErrNotConfigured
	}

	return inner.Restart(ctx)
}
