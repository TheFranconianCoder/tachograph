package app

import "time"

// setStatusSink installs the desktop event sink while a GUI child process is
// connected; headless and tray-only runs leave it nil.
func (a *App) setStatusSink(sink func(Status)) {
	a.sinkMu.Lock()
	a.statusSink = sink
	a.sinkMu.Unlock()
}

func (a *App) hasStatusSink() bool {
	a.sinkMu.RLock()
	defer a.sinkMu.RUnlock()

	return a.statusSink != nil
}

func (a *App) setShowWindow(show func()) {
	a.sinkMu.Lock()
	a.showWindow = show
	a.sinkMu.Unlock()
}

func (a *App) revealWindow() {
	a.sinkMu.RLock()
	show := a.showWindow
	a.sinkMu.RUnlock()
	if show != nil {
		show()
	}
}

// notifyStatus updates the tray and schedules a coalesced status frame. A scan
// that snapshots twenty worktrees produces one frame, not twenty.
func (a *App) notifyStatus() {
	a.refreshTray()
	a.sinkMu.RLock()
	hasSink := a.statusSink != nil
	a.sinkMu.RUnlock()
	if !hasSink {
		return
	}

	a.statusMu.Lock()
	defer a.statusMu.Unlock()
	if a.statusTimer != nil {
		return
	}
	a.statusTimer = time.AfterFunc(120*time.Millisecond, func() {
		a.statusMu.Lock()
		a.statusTimer = nil
		a.statusMu.Unlock()
		a.broadcastStatus()
	})
}

func (a *App) broadcastStatus() {
	a.sinkMu.RLock()
	sink := a.statusSink
	a.sinkMu.RUnlock()
	if sink != nil {
		sink(a.status())
	}
}
