package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	wailsupdater "github.com/wailsapp/wails/v3/pkg/updater"

	"github.com/TheFranconianCoder/tachograph/internal/desktop"
	tachoupdater "github.com/TheFranconianCoder/tachograph/internal/updater"
	"github.com/TheFranconianCoder/tachograph/internal/version"
	"github.com/TheFranconianCoder/tachograph/internal/web"
)

const (
	statusEvent       = "tachograph:status"
	statusMessageType = "status"
	guiRequestTimeout = 5 * time.Minute
)

func init() {
	application.RegisterEvent[Status](statusEvent)
}

type guiMessage struct {
	Type   string  `json:"type"`
	ID     uint64  `json:"id,omitempty"`
	Method string  `json:"method,omitempty"`
	Path   string  `json:"path,omitempty"`
	Body   string  `json:"body,omitempty"`
	OK     bool    `json:"ok,omitempty"`
	Error  string  `json:"error,omitempty"`
	Status *Status `json:"status,omitempty"`
}

func guiStatusLine(status Status) string {
	payload, err := json.Marshal(guiMessage{Type: statusMessageType, Status: &status})
	if err != nil {
		return ""
	}

	return string(payload)
}

// guiClient multiplexes concurrent API requests over the GUI child's stdout
// pipe and correlates the supervisor's responses by ID.
type guiClient struct {
	writer  io.Writer
	writeMu sync.Mutex
	mu      sync.Mutex
	pending map[uint64]chan guiMessage
	nextID  uint64
	closed  error
}

func newGUIClient(writer io.Writer) *guiClient {
	return &guiClient{writer: writer, pending: make(map[uint64]chan guiMessage)}
}

func (c *guiClient) call(method, path, body string) (string, error) {
	id, responseCh, err := c.register()
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(guiMessage{
		Type:   desktop.MessageRequest,
		ID:     id,
		Method: method,
		Path:   path,
		Body:   body,
	})
	if err != nil {
		c.remove(id)

		return "", fmt.Errorf("encode request: %w", err)
	}
	if err := c.writeLine(payload); err != nil {
		c.remove(id)

		return "", fmt.Errorf("send request to supervisor: %w", err)
	}
	timer := time.NewTimer(guiRequestTimeout)
	defer timer.Stop()
	select {
	case response := <-responseCh:
		if !response.OK {
			if text := strings.TrimSpace(response.Error); text != "" {
				return "", errors.New(text)
			}

			return "", errors.New("tachograph request failed")
		}

		return response.Body, nil
	case <-timer.C:
		c.remove(id)

		return "", errors.New("tachograph request timed out")
	}
}

func (c *guiClient) register() (uint64, chan guiMessage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed != nil {
		return 0, nil, c.closed
	}
	c.nextID++
	id := c.nextID
	responseCh := make(chan guiMessage, 1)
	c.pending[id] = responseCh

	return id, responseCh, nil
}

func (c *guiClient) remove(id uint64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

func (c *guiClient) writeLine(payload []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	payload = append(payload, '\n')
	_, err := c.writer.Write(payload)

	return err
}

func (c *guiClient) emitEvent(event desktop.GUIEvent) error {
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}

	return c.writeLine(payload)
}

type guiUpdateNotifier struct {
	client *guiClient
}

func (n *guiUpdateNotifier) UpdaterRestarting() {
	if n.client == nil {
		return
	}
	if err := n.client.emitEvent(desktop.GUIEvent{Event: "updater-restarting"}); err != nil {
		log.Printf("emit updater-restarting: %v", err)
	}
}

func (n *guiUpdateNotifier) UpdaterRestartFailed() {
	if n.client == nil {
		return
	}
	if err := n.client.emitEvent(desktop.GUIEvent{Event: "updater-restart-failed"}); err != nil {
		log.Printf("emit updater-restart-failed: %v", err)
	}
}

func (c *guiClient) resolve(message guiMessage) bool {
	c.mu.Lock()
	responseCh, ok := c.pending[message.ID]
	if ok {
		delete(c.pending, message.ID)
	}
	c.mu.Unlock()
	if !ok {
		return false
	}
	responseCh <- message

	return true
}

func (c *guiClient) close(err error) {
	if err == nil {
		err = errors.New("tachograph supervisor disconnected")
	}
	c.mu.Lock()
	if c.closed == nil {
		c.closed = err
	}
	pending := c.pending
	c.pending = make(map[uint64]chan guiMessage)
	c.mu.Unlock()
	for _, responseCh := range pending {
		responseCh <- guiMessage{Type: desktop.MessageResponse, Error: err.Error()}
	}
}

func newDesktopApp(service *WailsService, provider wailsupdater.Provider, adapter *tachoupdater.WailsAdapter) (*application.App, *application.WebviewWindow) {
	wailsApp := application.New(application.Options{
		Name:        "Tachograph",
		Description: "Local history recorder for every worktree",
		Icon:        appIconPNG,
		Services: []application.Service{
			application.NewService(service),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(web.Dist),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
			ActivationPolicy: application.ActivationPolicyAccessory,
		},
		Linux: application.LinuxOptions{
			ApplicationID: desktop.ApplicationID,
		},
	})
	initUpdater(wailsApp, provider, adapter)

	savedState := loadWindowState()
	startState := application.WindowStateNormal
	if savedState.Maximized {
		startState = application.WindowStateMaximised
	}
	window := wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Tachograph",
		Width:            1280,
		Height:           860,
		MinWidth:         960,
		MinHeight:        640,
		Frameless:        true,
		StartState:       startState,
		BackgroundColour: application.NewRGB(12, 15, 19),
		URL:              "/",
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 44,
			Backdrop:                application.MacBackdropTranslucent,
			TitleBar:                application.MacTitleBarHiddenInset,
		},
	})
	trackWindowState(window, savedState)

	return wailsApp, window
}

// initUpdater configures Wails' native updater on the GUI application and
// binds the adapter used by the local install endpoint.
func initUpdater(wailsApp *application.App, provider wailsupdater.Provider, adapter *tachoupdater.WailsAdapter) {
	if provider == nil {
		return
	}
	platform, arch := tachoupdater.Platform()
	if err := wailsApp.Updater.Init(wailsupdater.Config{
		CurrentVersion: version.String(),
		Providers:      []wailsupdater.Provider{provider},
		Window:         wailsupdater.WindowNone,
		Platform:       platform,
		Arch:           arch,
	}); err != nil {
		log.Printf("Tachograph updater unavailable: %v", err)

		return
	}
	if adapter != nil {
		adapter.Set(wailsApp.Updater)
	}
}

// RunGUIProcess starts the Wails window as a child of the tray supervisor. The
// window owns no recorder state: it sends validated API requests and receives
// status snapshots over its stdio pipes, and exits when the window closes, so
// the next open starts a fresh process.
func RunGUIProcess() error {
	if os.Getenv(desktop.TrayEnv) != "1" {
		return errors.New("the Wails GUI is started by the Tachograph supervisor")
	}
	runtime.LockOSThread()

	client := newGUIClient(os.Stdout)
	defer client.close(errors.New("tachograph GUI stopped"))
	token := tachoupdater.ResolveGitHubToken()
	adapter := tachoupdater.NewWailsAdapter()
	guiUpdater, provider := buildUpdateService(token, adapter, reopenMarker{}, &guiUpdateNotifier{client: client}, trayEnvironment{})
	service := NewStdioWailsService(client.call)
	service.setSelfUpdater(guiUpdater)
	wailsApp, window := newDesktopApp(service, provider, adapter)

	ready := make(chan struct{})
	pending := &guiStatusBuffer{}
	var readyOnce sync.Once
	wailsApp.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		readyOnce.Do(func() {
			close(ready)
			if status := pending.Take(); status != nil {
				wailsApp.Event.Emit(statusEvent, *status)
			}
		})
	})
	go handleGUICommands(wailsApp, os.Stdin, window, ready, pending, client)

	if err := wailsApp.Run(); err != nil {
		return fmt.Errorf("run Wails GUI: %w", err)
	}

	return nil
}

// RunStandaloneGUI runs the Wails window with an in-process backend for
// `wails3 dev`. Production still runs the GUI as a stdio child of the tray
// supervisor; development mirrors Steward's direct GUI entry point without a
// tray, IPC endpoint or separate child process.
func RunStandaloneGUI(cfg Config, cfgPath string, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.Default()
	}
	runtime.LockOSThread()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := waitForDevFrontend(ctx, logger); err != nil {
		return err
	}
	logger.Info("starting Tachograph development backend")
	instance, err := New(cfg, cfgPath, Options{Dev: true, SkipShellEnv: true}, logger)
	if err != nil {
		return err
	}
	token := tachoupdater.ResolveGitHubToken()
	adapter := tachoupdater.NewWailsAdapter()
	instanceUpdater, provider := buildUpdateService(token, adapter, reopenMarker{}, nil, trayEnvironment{})
	instance.setUpdater(instanceUpdater)
	serveErr, err := instance.start(ctx)
	if err != nil {
		return err
	}
	logger.Info("starting Wails window")
	defer func() {
		instance.setStatusSink(nil)
		cancel()
		instance.requestQuit()
		instance.shutdown()
	}()

	wailsApp, _ := newDesktopApp(NewWailsService(instance), provider, adapter)
	ready := make(chan struct{})
	pending := &guiStatusBuffer{}
	var readyOnce sync.Once
	wailsApp.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		readyOnce.Do(func() {
			close(ready)
			if status := pending.Take(); status != nil {
				wailsApp.Event.Emit(statusEvent, *status)
			}
		})
	})
	instance.setStatusSink(func(status Status) {
		select {
		case <-ready:
			wailsApp.Event.Emit(statusEvent, status)
		default:
			pending.Store(status)
		}
	})
	instance.notifyStatus()
	go func() {
		select {
		case err := <-serveErr:
			if err != nil {
				logger.Error("control service stopped", "err", err)
				wailsApp.Quit()
			}
		case <-ctx.Done():
		}
	}()

	if err := wailsApp.Run(); err != nil {
		return fmt.Errorf("run Wails GUI: %w", err)
	}

	return nil
}

// waitForDevFrontend gates the standalone development GUI on the Vite dev
// server. The Wails dev watcher starts it in the background; waiting here keeps
// the dev startup independent of the watcher's own TCP readiness probe.
func waitForDevFrontend(ctx context.Context, logger *slog.Logger) error {
	frontendURL := strings.TrimSpace(os.Getenv("FRONTEND_DEVSERVER_URL"))
	if frontendURL == "" {
		return nil
	}
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(60 * time.Second)
	logged := false
	var lastErr error
	for {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, frontendURL, nil)
		if err != nil {
			return fmt.Errorf("invalid FRONTEND_DEVSERVER_URL: %w", err)
		}
		response, requestErr := client.Do(request)
		if requestErr == nil {
			//nolint:errcheck // closing the probe response has no recovery path
			_ = response.Body.Close()
			logger.Info("frontend dev server ready", "url", frontendURL)

			return nil
		}
		lastErr = requestErr
		if time.Now().After(deadline) {
			return fmt.Errorf("frontend dev server at %s is not reachable: %w", frontendURL, lastErr)
		}
		if !logged {
			logger.Info("waiting for frontend dev server", "url", frontendURL)
			logged = true
		}
		timer := time.NewTimer(250 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()

			return ctx.Err()
		case <-timer.C:
		}
	}
}

type guiStatusBuffer struct {
	mu     sync.Mutex
	latest *Status
}

func (b *guiStatusBuffer) Store(status Status) {
	b.mu.Lock()
	b.latest = &status
	b.mu.Unlock()
}

func (b *guiStatusBuffer) Take() *Status {
	b.mu.Lock()
	defer b.mu.Unlock()
	status := b.latest
	b.latest = nil

	return status
}

// handleGUICommands reads newline-delimited commands, status frames and RPC
// responses from the tray supervisor.
func handleGUICommands(wailsApp *application.App, input io.Reader, window *application.WebviewWindow, ready <-chan struct{}, pending *guiStatusBuffer, client *guiClient) {
	ctx := wailsApp.Context()
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 0, 64*1024), desktop.MaxMessageSize)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var message guiMessage
		if err := json.Unmarshal([]byte(line), &message); err != nil {
			log.Printf("GUI: invalid message: %v", err)

			continue
		}
		switch message.Type {
		case desktop.MessageFocus:
			go func() {
				if waitGUIReady(ctx, ready) {
					focusWindow(window)
				}
			}()
		case statusMessageType:
			if message.Status == nil {
				continue
			}
			select {
			case <-ready:
				wailsApp.Event.Emit(statusEvent, *message.Status)
			default:
				pending.Store(*message.Status)
			}
		case desktop.MessageResponse:
			if !client.resolve(message) {
				log.Printf("GUI: response for unknown request %d", message.ID)
			}
		default:
			log.Printf("GUI: unknown message type: %q", message.Type)
		}
	}
	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		log.Printf("GUI: read supervisor messages: %v", err)
	}
	client.close(errors.New("tachograph supervisor disconnected"))
	// If stdin closes, the tray process is gone; do not remain as an orphan.
	if ctx.Err() == nil && waitGUIReady(ctx, ready) {
		wailsApp.Quit()
	}
}

func focusWindow(window *application.WebviewWindow) {
	window.Show()
	window.UnMinimise()
	window.Focus()
}

func waitGUIReady(ctx context.Context, ready <-chan struct{}) bool {
	select {
	case <-ready:
		return true
	case <-ctx.Done():
		return false
	}
}
