package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/TheFranconianCoder/tachograph/internal/updater"
)

// WailsService is the Wails-bound bridge for the desktop GUI. It forwards the
// existing validated API requests either to an in-process app (tests and
// embedded use) or to the tray supervisor over the GUI child's stdio transport.
type WailsService struct {
	app         *App
	handler     http.Handler
	transport   func(method, path, body string) (string, error)
	selfUpdater *updater.Service
}

// NewWailsService creates the desktop bridge around a running app.
func NewWailsService(app *App) *WailsService {
	service := &WailsService{app: app, handler: app.handler()}
	service.setSelfUpdater(app.updates)

	return service
}

// NewStdioWailsService creates the desktop bridge for a GUI child process that
// sends requests to the tray supervisor over its stdio pipes.
func NewStdioWailsService(transport func(method, path, body string) (string, error)) *WailsService {
	return &WailsService{transport: transport}
}

// setSelfUpdater enables the native self-update install endpoint in the GUI
// process. The supervisor rejects installs because it owns no Wails updater.
func (s *WailsService) setSelfUpdater(service *updater.Service) {
	if s == nil || service == nil || !service.CanInstall() {
		return
	}
	s.selfUpdater = service
}

// Invoke executes one API request and returns the JSON response.
func (s *WailsService) Invoke(method, path, body string) (string, error) {
	if s == nil {
		return "", errors.New("tachograph service is not ready")
	}
	path = strings.TrimSpace(path)
	if !strings.HasPrefix(path, "/api/v1/") {
		return "", fmt.Errorf("unsupported API path %q", path)
	}
	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		method = http.MethodGet
	}
	if method == http.MethodPost && path == "/api/v1/update/install" {
		if s.selfUpdater == nil {
			return "", errors.New("tachograph updater is not available in this process")
		}
		result, err := s.selfUpdater.InstallSelfUpdate()
		if err != nil {
			return "", err
		}
		payload, err := json.Marshal(result)
		if err != nil {
			return "", err
		}

		return string(payload), nil
	}
	if s.handler != nil {
		return s.invokeLocal(method, path, body)
	}
	if s.transport != nil {
		return s.transport(method, path, body)
	}

	return "", errors.New("tachograph service is not ready")
}

func (s *WailsService) invokeLocal(method, path, body string) (string, error) {
	if s.app == nil {
		return "", errors.New("tachograph service is not ready")
	}
	req, err := http.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Host = "127.0.0.1"
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := &localResponse{header: make(http.Header), status: http.StatusOK}
	s.handler.ServeHTTP(rec, req)

	return decodeResponse(rec.status, rec.body.Bytes())
}

func decodeResponse(status int, payload []byte) (string, error) {
	if status >= http.StatusBadRequest {
		// Keep the validation error contract of the HTTP handlers intact for
		// callers while turning it into a native Wails rejection.
		var failure struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(payload, &failure) == nil && strings.TrimSpace(failure.Error) != "" {
			return "", errors.New(failure.Error)
		}
		if text := strings.TrimSpace(string(payload)); text != "" {
			return "", errors.New(text)
		}

		return "", fmt.Errorf("request failed with %d", status)
	}
	if len(payload) == 0 {
		return "", nil
	}

	return string(payload), nil
}

type localResponse struct {
	header      http.Header
	body        bytes.Buffer
	status      int
	wroteHeader bool
}

func (r *localResponse) Header() http.Header { return r.header }

func (r *localResponse) WriteHeader(status int) {
	if r.wroteHeader {
		return
	}
	r.status = status
	r.wroteHeader = true
}

func (r *localResponse) Write(p []byte) (int, error) {
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}

	return r.body.Write(p)
}
