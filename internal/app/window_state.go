package app

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/TheFranconianCoder/tachograph/internal/paths"
)

type windowState struct {
	Maximized bool `json:"maximized"`
}

func loadWindowState() windowState {
	data, err := os.ReadFile(paths.WindowStateFile())
	if err != nil {
		return windowState{}
	}
	var state windowState
	if err := json.Unmarshal(data, &state); err != nil {
		return windowState{}
	}

	return state
}

func saveWindowState(state windowState) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	path := paths.WindowStateFile()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".window-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	//nolint:errcheck // best-effort cleanup of a temp file
	defer func() { _ = os.Remove(tmpName) }()
	if err := tmp.Chmod(0o600); err != nil {
		//nolint:errcheck // already handling a chmod failure
		_ = tmp.Close()

		return err
	}
	if _, err := tmp.Write(data); err != nil {
		//nolint:errcheck // already handling a write failure
		_ = tmp.Close()

		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	return os.Rename(tmpName, path)
}

type windowStateTracker struct {
	mu        sync.Mutex
	maximized bool
	save      func(bool) error
}

func (t *windowStateTracker) set(maximized bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.maximized == maximized {
		return
	}
	t.maximized = maximized
	if err := t.save(maximized); err != nil {
		log.Printf("save window state: %v", err)
	}
}

func trackWindowState(window *application.WebviewWindow, saved windowState) {
	tracker := &windowStateTracker{
		maximized: saved.Maximized,
		save: func(maximized bool) error {
			return saveWindowState(windowState{Maximized: maximized})
		},
	}
	window.OnWindowEvent(events.Common.WindowMaximise, func(*application.WindowEvent) {
		tracker.set(true)
	})
	window.OnWindowEvent(events.Common.WindowUnMaximise, func(*application.WindowEvent) {
		tracker.set(false)
	})
	window.OnWindowEvent(events.Common.WindowRestore, func(*application.WindowEvent) {
		tracker.set(false)
	})
}
