package app

import (
	"sync"

	"github.com/TheFranconianCoder/tachograph/internal/version"
)

const (
	trayStateIdle     = "idle"
	trayStatePolling  = "polling"
	trayStateWatching = "watching"
)

// traySummary is the aggregate recorder state shown by the tray icon.
type traySummary struct {
	State    string
	Paused   bool
	Watching int
	Polling  int
	Idle     int
}

// trayIcon carries the active desktop tray adapter. The tray supervisor installs
// the callback; tests and headless runs leave it nil.
type trayIcon struct {
	mu     sync.Mutex
	update func(state, tooltip string)
}

func (t *trayIcon) setUpdate(update func(state, tooltip string)) {
	t.mu.Lock()
	t.update = update
	t.mu.Unlock()
}

// refreshTray repaints the icon and tooltip when the aggregate state changed.
func (a *App) refreshTray() {
	if a.tray == nil {
		return
	}
	summary := a.traySummary()
	tooltip := trayTooltip(summary)
	a.tray.mu.Lock()
	update := a.tray.update
	a.tray.mu.Unlock()
	if update != nil {
		update(summary.State, tooltip)
	}
}

// traySummary folds the per-worktree states into one icon state. Watching wins
// over polling, polling over idle; a paused recorder is idle regardless of the
// watchers that were live before the pause.
func (a *App) traySummary() traySummary {
	paused := a.supervisor != nil && a.supervisor.Paused()
	summary := traySummary{Paused: paused}
	for _, project := range a.projectsSnapshot() {
		for _, worktree := range project.Worktrees {
			switch worktree.Watcher {
			case trayStateWatching:
				summary.Watching++
			case trayStatePolling:
				summary.Polling++
			case trayStateIdle:
				summary.Idle++
			}
		}
	}

	switch {
	case paused, summary.Watching == 0 && summary.Polling == 0:
		summary.State = trayStateIdle
	case summary.Watching > 0:
		summary.State = trayStateWatching
	default:
		summary.State = trayStatePolling
	}

	return summary
}

// trayTooltip is the hover text: the product, the version and the state.
func trayTooltip(summary traySummary) string {
	state := "idle"
	switch {
	case summary.Paused:
		state = "paused"
	case summary.State == trayStateWatching:
		state = "watching"
	case summary.State == trayStatePolling:
		state = "polling"
	}

	return "Tachograph " + version.String() + " — " + state
}
