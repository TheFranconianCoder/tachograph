package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/gogpu/systray"

	"github.com/TheFranconianCoder/tachograph/internal/desktop"
	"github.com/TheFranconianCoder/tachograph/internal/ipc"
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
	closeIPC := func() {
		if ipcServer != nil {
			//nolint:errcheck // best-effort socket cleanup during shutdown
			_ = ipcServer.Close()
		}
	}
	instance, err := New(cfg, cfgPath, opts, logger)
	if err != nil {
		closeIPC()

		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	serveErr, err := instance.start(ctx)
	if err != nil {
		closeIPC()

		return err
	}
	var (
		gui          *desktop.GUIProcess
		tray         *systray.SystemTray
		shutdownOnce sync.Once
	)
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
	instance.refreshTray()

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

	if !opts.NoOpen && cfg.UI.Open {
		gui.Open()
	}

	runErr := tray.Run()
	shutdown()
	if runErr != nil {
		return fmt.Errorf("run tray: %w", runErr)
	}

	return nil
}
