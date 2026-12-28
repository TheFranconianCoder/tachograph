package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/TheFranconianCoder/tachograph/internal/desktop"
	"github.com/TheFranconianCoder/tachograph/internal/paths"
	"github.com/TheFranconianCoder/tachograph/internal/updater"
	"github.com/TheFranconianCoder/tachograph/internal/version"
	wailsupdater "github.com/wailsapp/wails/v3/pkg/updater"
)

// UpdateStatus is the public self-update state exposed through /api/v1/status.
type UpdateStatus struct {
	LastCheck       string `json:"lastCheck,omitempty"`
	LastError       string `json:"lastError,omitempty"`
	Current         string `json:"current"`
	ReleaseVerified bool   `json:"releaseVerified"`
	Available       bool   `json:"available"`
	Version         string `json:"version,omitempty"`
	ReleaseURL      string `json:"releaseUrl,omitempty"`
	Notes           string `json:"notes,omitempty"`
	PublishedAt     string `json:"publishedAt,omitempty"`
	AssetName       string `json:"assetName,omitempty"`
}

func updateStatusFromState(state updater.State) UpdateStatus {
	status := UpdateStatus{
		LastError:       state.LastError,
		Current:         state.Self.Current,
		ReleaseVerified: state.Self.ReleaseVerified,
		Available:       state.Self.Available,
		Version:         state.Self.Version,
		ReleaseURL:      state.Self.ReleaseURL,
		Notes:           state.Self.Notes,
		PublishedAt:     state.Self.PublishedAt,
		AssetName:       state.Self.AssetName,
	}
	if status.Current == "" {
		status.Current = version.String()
	}
	if !state.LastCheck.IsZero() {
		status.LastCheck = state.LastCheck.UTC().Format(time.RFC3339)
	}

	return status
}

type reopenMarker struct{}

func (reopenMarker) Write() error { return paths.WriteReopenMarker() }
func (reopenMarker) Clear()       { paths.ClearReopenMarker() }

type trayEnvironment struct{}

func (trayEnvironment) TrayManaged() bool { return os.Getenv(desktop.TrayEnv) == "1" }

// buildUpdateService wires the GitHub release checker, state cache and optional
// native installer into an update service.
func buildUpdateService(token string, installer updater.SelfInstaller, reopen updater.ReopenMarker, notifier updater.SelfUpdateNotifier, host updater.TrayEnvironment) (*updater.Service, wailsupdater.Provider) {
	provider, err := updater.NewProvider(token)
	var (
		providerIface wailsupdater.Provider
		checker       updater.ReleaseChecker
	)
	if err != nil {
		slog.Warn("Tachograph updater unavailable", "err", err)
	} else if provider != nil {
		providerIface = provider
		checker = updater.NewReleaseChecker(provider)
	}
	service := updater.New(updater.Dependencies{
		Releases:      checker,
		Versions:      updater.NewVersionClient(version.String(), token),
		States:        updater.NewFileStateRepository(paths.UpdateStateFile()),
		Version:       version.String(),
		SelfInstaller: installer,
		ReopenMarker:  reopen,
		Notifier:      notifier,
		Host:          host,
	})

	return service, providerIface
}

func (a *App) setUpdater(service *updater.Service) {
	a.updates = service
}

func (a *App) setUpdateMenuRefresh(refresh func()) {
	a.updateMenu = refresh
}

func (a *App) updateState() updater.State {
	if a.updates == nil {
		return updater.State{Self: updater.SelfStatus{Current: version.String()}}
	}

	return a.updates.LoadState()
}

func (a *App) updateStatus() UpdateStatus {
	return updateStatusFromState(a.updateState())
}

// CheckUpdates runs a forced or due update check and broadcasts the refreshed
// status document and tray update marker.
func (a *App) CheckUpdates(ctx context.Context, force bool) (updater.State, bool) {
	if a.updates == nil {
		return updater.State{}, false
	}
	a.updateMu.Lock()
	defer a.updateMu.Unlock()
	state, ran := a.updates.CheckIfDue(ctx, force)
	if ran {
		a.notifyStatus()
		if hook := a.updateMenu; hook != nil {
			hook()
		}
	}

	return state, ran
}

func (a *App) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if a.updates == nil {
		writeError(w, http.StatusServiceUnavailable, "updater is not configured")

		return
	}
	state, _ := a.CheckUpdates(r.Context(), true)
	writeJSON(w, http.StatusOK, updateStatusFromState(state))
}

func (a *App) handleUpdateCheckSetting(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	a.mu.Lock()
	cfg := a.cfg
	cfg.CheckForUpdates = request.Enabled
	if err := SaveConfig(a.cfgPath, cfg); err != nil {
		a.mu.Unlock()
		writeError(w, http.StatusInternalServerError, err.Error())

		return
	}
	a.cfg = cfg
	a.mu.Unlock()
	a.notifyStatus()
	writeJSON(w, http.StatusOK, map[string]bool{"checkForUpdates": request.Enabled})
}

func (a *App) handleOpenOnStart(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	a.mu.Lock()
	cfg := a.cfg
	cfg.UI.Open = request.Enabled
	if err := SaveConfig(a.cfgPath, cfg); err != nil {
		a.mu.Unlock()
		writeError(w, http.StatusInternalServerError, err.Error())

		return
	}
	a.cfg = cfg
	a.mu.Unlock()
	a.notifyStatus()
	writeJSON(w, http.StatusOK, map[string]bool{"openOnStart": request.Enabled})
}

func (a *App) handleOpenURL(w http.ResponseWriter, r *http.Request) {
	var request struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")

		return
	}
	rawURL := strings.TrimSpace(request.URL)
	if !strings.HasPrefix(rawURL, "https://") && !strings.HasPrefix(rawURL, "http://") {
		writeError(w, http.StatusBadRequest, "unsupported URL")

		return
	}
	if err := openExternalURL(rawURL); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())

		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"opened": true})
}

func (a *App) configSnapshot() Config {
	a.mu.RLock()
	defer a.mu.RUnlock()

	return a.cfg
}
