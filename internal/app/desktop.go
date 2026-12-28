package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/gogpu/systray"

	"github.com/TheFranconianCoder/tachograph/internal/desktop"
	"github.com/TheFranconianCoder/tachograph/internal/ipc"
	"github.com/TheFranconianCoder/tachograph/internal/paths"
	tachoupdater "github.com/TheFranconianCoder/tachograph/internal/updater"
	"github.com/TheFranconianCoder/tachograph/internal/version"
)

// RunTray starts Tachograph's tray supervisor with the recorder and control
// API. The Wails window runs in a separate GUI child process, launched on
// demand; closing the window ends that process while the tray keeps recording.
func RunTray(cfg Config, cfgPath string, opts Options, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.Default()
	}
	exe, exeErr := os.Executable()
	if exeErr != nil {
		logger.Warn("could not resolve executable path for desktop integration", "err", exeErr)
	}
	if err := desktop.EnsureDesktopEntry(desktop.ApplicationID, "Tachograph", "Local history recorder for every Git worktree", appIconPNG, exe); err != nil {
		logger.Warn("desktop integration failed", "err", err)
	}
	ipcServer, err := ipc.Listen()
	if errors.Is(err, ipc.ErrAlreadyRunning) {
		if !opts.NoOpen {
			//nolint:errcheck // the existing tray owns the open request
			_ = ipc.RequestOpen()
		}

		return nil
	}
	if err != nil {
		logger.Warn("tray IPC unavailable", "err", err)
		ipcServer = nil
	}
	instance, err := New(cfg, cfgPath, opts, logger)
	if err != nil {
		if ipcServer != nil {
			//nolint:errcheck // best-effort cleanup after startup failure
			_ = ipcServer.Close()
		}

		return err
	}
	updateService, _ := buildUpdateService(tachoupdater.ResolveGitHubToken(), nil, nil, nil, nil)
	instance.setUpdater(updateService)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	serveErr, err := instance.start(ctx)
	if err != nil {
		if ipcServer != nil {
			//nolint:errcheck // best-effort cleanup after startup failure
			_ = ipcServer.Close()
		}

		return err
	}

	var (
		gui          *desktop.GUIProcess
		tray         *systray.SystemTray
		shutdownOnce sync.Once
		ipcMu        sync.Mutex
	)
	closeIPC := func() {
		ipcMu.Lock()
		server := ipcServer
		ipcServer = nil
		ipcMu.Unlock()
		if server != nil {
			//nolint:errcheck // best-effort socket cleanup during shutdown
			_ = server.Close()
		}
	}
	openIPC := func() {
		server, listenErr := ipc.Listen()
		if listenErr != nil {
			logger.Warn("tray IPC unavailable", "err", listenErr)

			return
		}
		ipcMu.Lock()
		if ipcServer != nil {
			ipcMu.Unlock()
			//nolint:errcheck // closing a duplicate control endpoint has no recovery path
			_ = server.Close()

			return
		}
		ipcServer = server
		ipcMu.Unlock()
		go server.Serve(gui.Open)
	}
	shutdown := func() {
		shutdownOnce.Do(func() {
			logger.Info("shutting down Tachograph")
			instance.requestQuit()
			cancel()
			closeIPC()
			if gui != nil {
				gui.Stop()
			}
			if tray != nil {
				tray.Remove()
			}
			instance.shutdown()
		})
	}

	localService := NewWailsService(instance)
	gui = desktop.NewGUIProcess(exe, func(request desktop.RPCRequest) (string, error) {
		return localService.Invoke(request.Method, request.Path, request.Body)
	}, func() {
		instance.setStatusSink(func(status Status) {
			if line := guiStatusLine(status); line != "" {
				if err := gui.Send(line); err != nil {
					logger.Debug("could not send status to GUI", "err", err)
				}
			}
		})
		instance.notifyStatus()
	}, func() {
		instance.setStatusSink(nil)
	})
	instance.setShowWindow(gui.Open)
	desktop.InstallReopenHandler(gui.Open)
	if ipcServer != nil {
		go ipcServer.Serve(gui.Open)
	}

	tray, err = systray.New(&systray.Options{ID: "tachograph"})
	if err != nil {
		shutdown()

		return fmt.Errorf("create tray: %w", err)
	}
	menu := systray.NewMenu()
	menu.Add("Open Tachograph", gui.Open)
	menu.Add("Pause/Resume recording", instance.toggleRecording)
	menu.AddSeparator()
	updateItem := menu.Add("Not checked yet", nil)
	updateItem.SetDisabled(true)
	var (
		checkMu        sync.Mutex
		refreshUpdate  func()
		runUpdateCheck func(bool)
		updaterRestart atomic.Bool
	)
	checkItem := menu.Add("Check for updates", func() {
		go runUpdateCheck(true)
	})
	menu.AddSeparator()
	menu.Add("Quit Tachograph", shutdown)
	tray.SetIcon(trayStateIcon(trayStateIdle))
	tray.SetTooltip("Tachograph " + version.String())
	tray.SetMenu(menu)
	tray.OnClick(gui.Open)
	tray.Show()
	instance.tray.setUpdate(func(state, tooltip string) {
		tray.SetIcon(trayStateIcon(state))
		tray.SetTooltip(tooltip)
	})
	refreshUpdate = func() {
		state := instance.updateState()
		label := "Not checked yet"
		enabled := false
		switch {
		case state.Self.Available:
			if state.Self.Version != "" {
				label = "Update " + state.Self.Version + " available"
			} else {
				label = "Update available"
			}
			enabled = true
		case state.LastCheck.IsZero():
		case state.LastError != "":
			label = "Update check failed"
		default:
			label = "Up to date"
		}
		updateItem.SetLabel(label)
		updateItem.SetDisabled(!enabled)
		if enabled {
			updateItem.SetOnClick(gui.Open)
		} else {
			updateItem.SetOnClick(nil)
		}
	}
	runUpdateCheck = func(force bool) {
		checkMu.Lock()
		defer checkMu.Unlock()
		checkItem.SetLabel("Checking for updates…")
		checkItem.SetDisabled(true)
		defer func() {
			checkItem.SetLabel("Check for updates")
			checkItem.SetDisabled(false)
		}()
		_, _ = instance.CheckUpdates(ctx, force)
		refreshUpdate()
		instance.refreshTray()
	}
	instance.setUpdateMenuRefresh(refreshUpdate)
	refreshUpdate()
	instance.refreshTray()

	gui.SetEventHandler(func(event desktop.GUIEvent) {
		switch event.Event {
		case "updates":
			refreshUpdate()
			instance.refreshTray()
		case "updater-restarting":
			// Release the control endpoint before Wails' helper relaunches the
			// updated binary, so the new tray binds instead of waking this one.
			closeIPC()
			updaterRestart.Store(true)
			go func() {
				for updaterRestart.Load() {
					if !gui.Running() {
						shutdown()

						return
					}
					time.Sleep(25 * time.Millisecond)
				}
			}()
		case "updater-restart-failed":
			updaterRestart.Store(false)
			openIPC()
		default:
			logger.Info("GUI event", "event", event.Event)
		}
	})

	go func() {
		for {
			if !instance.configSnapshot().CheckForUpdates {
				timer := time.NewTimer(time.Hour)
				select {
				case <-ctx.Done():
					timer.Stop()

					return
				case <-timer.C:
					continue
				}
			}
			state, _ := instance.CheckUpdates(ctx, false)
			refreshUpdate()
			instance.refreshTray()
			wait := time.Until(tachoupdater.NextDue(state.LastCheck, time.Now()))
			if wait < time.Second {
				wait = time.Second
			}
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()

				return
			case <-timer.C:
			}
		}
	}()

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	go func() {
		select {
		case sig := <-signals:
			logger.Info("received signal; stopping Tachograph", "signal", sig.String())
			shutdown()
		case <-instance.quit:
			logger.Info("quit requested")
			shutdown()
		case <-ctx.Done():
			shutdown()
		case err := <-serveErr:
			if err != nil {
				logger.Error("control service stopped", "err", err)
			}
			shutdown()
		}
	}()

	reopen := paths.ConsumeReopenMarker()
	if reopen || (!opts.NoOpen && cfg.UI.Open) {
		gui.Open()
	}

	runErr := tray.Run()
	shutdown()
	if runErr != nil {
		return fmt.Errorf("run tray: %w", runErr)
	}

	return nil
}
