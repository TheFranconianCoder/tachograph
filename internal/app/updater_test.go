package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TheFranconianCoder/tachograph/internal/updater"
)

type fakeReleaseChecker struct {
	info *updater.ReleaseInfo
	err  error
}

func (f fakeReleaseChecker) Check(context.Context, string) (*updater.ReleaseInfo, error) {
	return f.info, f.err
}

type fakeVersionVerifier struct{ ok bool }

func (f fakeVersionVerifier) VersionExists(context.Context, string) bool { return f.ok }

type fakeSelfInstaller struct {
	release     *updater.SelfRelease
	downloadErr error
}

func (f fakeSelfInstaller) Check(context.Context) (*updater.SelfRelease, error) {
	return f.release, nil
}

func (f fakeSelfInstaller) DownloadAndInstall(context.Context) error { return f.downloadErr }
func (f fakeSelfInstaller) Restart(context.Context) error            { return nil }

func TestStatusIncludesUpdateState(t *testing.T) {
	stateRepo := updater.NewFileStateRepository(filepath.Join(t.TempDir(), "updates.json"))
	if err := stateRepo.Save(updater.State{
		LastCheck: time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC),
		Self: updater.SelfStatus{
			Current:         "2.0.0",
			ReleaseVerified: true,
			Available:       true,
			Version:         "2.0.1",
			ReleaseURL:      "https://example.invalid/release",
		},
	}); err != nil {
		t.Fatal(err)
	}
	app := &App{
		cfg:      DefaultConfig(),
		cfgPath:  filepath.Join(t.TempDir(), "config.yaml"),
		tray:     &trayIcon{},
		projects: []ProjectStatus{},
		updates:  updater.New(updater.Dependencies{States: stateRepo, Version: "2.0.0"}),
	}
	status := app.status()
	if !status.Update.Available || status.Update.Version != "2.0.1" || !status.Update.ReleaseVerified {
		t.Fatalf("update status = %+v", status.Update)
	}
	if status.Update.LastCheck != "2026-12-24T12:00:00Z" || !status.CheckForUpdates || !status.OpenOnStart {
		t.Fatalf("status fields: check=%v open=%v last=%q", status.CheckForUpdates, status.OpenOnStart, status.Update.LastCheck)
	}
}

func TestUpdateCheckEndpoint(t *testing.T) {
	stateRepo := updater.NewFileStateRepository(filepath.Join(t.TempDir(), "updates.json"))
	checker := fakeReleaseChecker{info: &updater.ReleaseInfo{
		Version:     "2.0.1",
		Notes:       "changes",
		ReleaseURL:  "https://example.invalid/release",
		AssetName:   "tachograph-linux-amd64",
		PublishedAt: time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC),
	}}
	app := &App{
		cfg:      DefaultConfig(),
		cfgPath:  filepath.Join(t.TempDir(), "config.yaml"),
		tray:     &trayIcon{},
		projects: []ProjectStatus{},
		updates: updater.New(updater.Dependencies{
			Releases: checker,
			Versions: fakeVersionVerifier{ok: true},
			States:   stateRepo,
			Version:  "2.0.0",
		}),
	}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/update/check", nil)
	recorder := httptest.NewRecorder()
	app.handleUpdateCheck(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	var status UpdateStatus
	if err := json.Unmarshal(recorder.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if !status.Available || status.Version != "2.0.1" || status.Current != "2.0.0" || !status.ReleaseVerified {
		t.Fatalf("update status = %+v", status)
	}
	saved := stateRepo.Load()
	if !saved.Self.Available || saved.Self.Version != "2.0.1" {
		t.Fatalf("saved state = %+v", saved)
	}
}

func TestUpdateAndStartupSettingsEndpoints(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	app := &App{
		cfg:      DefaultConfig(),
		cfgPath:  path,
		tray:     &trayIcon{},
		projects: []ProjectStatus{},
	}

	request := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/api/v1/update/check", strings.NewReader(`{"enabled":false}`))
	recorder := httptest.NewRecorder()
	app.handleUpdateCheckSetting(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("update setting status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	loaded, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.CheckForUpdates {
		t.Fatal("checkForUpdates was not persisted as false")
	}

	request = httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/api/v1/ui/open", strings.NewReader(`{"enabled":false}`))
	recorder = httptest.NewRecorder()
	app.handleOpenOnStart(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("open-on-start status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	loaded, err = LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.UI.Open {
		t.Fatal("ui.open was not persisted as false")
	}
}

func TestWailsServiceInterceptsSelfUpdateInstall(t *testing.T) {
	states := updater.NewFileStateRepository(filepath.Join(t.TempDir(), "updates.json"))
	service := updater.New(updater.Dependencies{
		States:        states,
		Version:       "2.0.0",
		SelfInstaller: fakeSelfInstaller{release: &updater.SelfRelease{Version: "2.0.1"}, downloadErr: context.DeadlineExceeded},
	})
	transportCalled := false
	wailsService := NewStdioWailsService(func(string, string, string) (string, error) {
		transportCalled = true

		return "", nil
	})
	wailsService.setSelfUpdater(service)
	body, err := wailsService.Invoke(http.MethodPost, "/api/v1/update/install", "")
	if err != nil {
		t.Fatal(err)
	}
	if transportCalled {
		t.Fatal("install request was forwarded to the supervisor")
	}
	var result updater.SelfUpdateResult
	if err := json.Unmarshal([]byte(body), &result); err != nil {
		t.Fatal(err)
	}
	if result.Success || !strings.Contains(result.Error, "deadline exceeded") {
		t.Fatalf("result = %+v", result)
	}
}

func TestTraySummaryMarksAvailableUpdate(t *testing.T) {
	stateRepo := updater.NewFileStateRepository(filepath.Join(t.TempDir(), "updates.json"))
	if err := stateRepo.Save(updater.State{Self: updater.SelfStatus{Available: true, Version: "2.0.1", Current: "2.0.0"}}); err != nil {
		t.Fatal(err)
	}
	app := &App{
		projects: []ProjectStatus{},
		tray:     &trayIcon{},
		updates:  updater.New(updater.Dependencies{States: stateRepo, Version: "2.0.0"}),
	}
	summary := app.traySummary()
	if !summary.UpdateAvailable || summary.UpdateVersion != "2.0.1" {
		t.Fatalf("summary = %+v", summary)
	}
	if !strings.Contains(trayTooltip(summary), "update 2.0.1 available") {
		t.Fatalf("tooltip = %q", trayTooltip(summary))
	}
}
