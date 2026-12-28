package updater

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeReleases struct {
	info  *ReleaseInfo
	err   error
	calls int
}

func (f *fakeReleases) Check(ctx context.Context, _ string) (*ReleaseInfo, error) {
	f.calls++
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return f.info, f.err
}

type fakeVersions struct{ ok bool }

func (f fakeVersions) VersionExists(context.Context, string) bool { return f.ok }

type memoryStates struct {
	state State
	saves int
}

func (m *memoryStates) Load() State { return m.state }

func (m *memoryStates) Save(state State) error {
	m.state = state
	m.saves++

	return nil
}

type fakeInstaller struct {
	release     *SelfRelease
	checkErr    error
	downloadErr error
	restartErr  error
	restarted   chan struct{}
}

func (f *fakeInstaller) Check(context.Context) (*SelfRelease, error) {
	return f.release, f.checkErr
}

func (f *fakeInstaller) DownloadAndInstall(context.Context) error { return f.downloadErr }

func (f *fakeInstaller) Restart(context.Context) error {
	if f.restarted != nil {
		select {
		case f.restarted <- struct{}{}:
		default:
		}
	}

	return f.restartErr
}

type memoryMarker struct {
	written bool
	cleared bool
}

func (m *memoryMarker) Write() error {
	m.written = true

	return nil
}
func (m *memoryMarker) Clear() { m.cleared = true }

type fakeNotifier struct {
	restarting bool
	failed     bool
}

func (n *fakeNotifier) UpdaterRestarting()    { n.restarting = true }
func (n *fakeNotifier) UpdaterRestartFailed() { n.failed = true }

type fakeHost struct{ managed bool }

func (h fakeHost) TrayManaged() bool { return h.managed }

func TestCheckCachesAndDetectsRelease(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	releases := &fakeReleases{info: &ReleaseInfo{
		Version:     "2.0.1",
		Notes:       "changes",
		ReleaseURL:  "https://example.invalid/release",
		AssetName:   "tachograph-linux-amd64",
		PublishedAt: time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC),
	}}
	states := &memoryStates{}
	svc := New(Dependencies{
		Releases: releases,
		Versions: fakeVersions{ok: true},
		States:   states,
		Version:  "2.0.0",
	})
	svc.now = func() time.Time { return now }

	state, ran := svc.CheckIfDue(context.Background(), false)
	if !ran {
		t.Fatal("first check must run")
	}
	if state.LastError != "" {
		t.Fatalf("unexpected error: %s", state.LastError)
	}
	if !state.Self.Available || state.Self.Version != "2.0.1" || !state.Self.ReleaseVerified {
		t.Fatalf("release update not detected: %+v", state.Self)
	}
	if state.Self.ReleaseURL != "https://example.invalid/release" || state.Self.Notes != "changes" {
		t.Fatalf("release metadata missing: %+v", state.Self)
	}
	if states.saves != 1 || state.UpdateCount() != 1 {
		t.Fatalf("saves=%d count=%d", states.saves, state.UpdateCount())
	}

	svc.now = func() time.Time { return now.Add(time.Hour) }
	releases.info = nil
	cached, ran := svc.CheckIfDue(context.Background(), false)
	if ran || cached.Self.Version != "2.0.1" {
		t.Fatalf("cache not used: ran=%v state=%+v", ran, cached)
	}
	if releases.calls != 1 {
		t.Fatalf("cached check called releases %d times", releases.calls)
	}
	svc.now = func() time.Time { return now.Add(7 * time.Hour) }
	if _, ran := svc.CheckIfDue(context.Background(), false); !ran {
		t.Fatal("seven-hour check must run")
	}
	if _, ran := svc.CheckIfDue(context.Background(), true); !ran {
		t.Fatal("forced check must run")
	}
}

func TestCheckCollectsReleaseErrors(t *testing.T) {
	states := &memoryStates{}
	svc := New(Dependencies{
		Releases: &fakeReleases{err: errors.New("release lookup failed")},
		Versions: fakeVersions{},
		States:   states,
		Version:  "2.0.0",
	})
	state := svc.Check(context.Background())
	if state.Self.Available || !strings.Contains(state.LastError, "release lookup failed") {
		t.Fatalf("state = %+v", state)
	}
}

func TestInstallSelfUpdateSuccess(t *testing.T) {
	restarted := make(chan struct{}, 1)
	installer := &fakeInstaller{release: &SelfRelease{Version: "2.0.1"}, restarted: restarted}
	states := &memoryStates{state: State{Self: SelfStatus{
		Current:   "2.0.0",
		Available: true,
		Version:   "2.0.1",
	}}}
	marker := &memoryMarker{}
	notifier := &fakeNotifier{}
	svc := New(Dependencies{
		States:        states,
		Version:       "2.0.0",
		SelfInstaller: installer,
		ReopenMarker:  marker,
		Notifier:      notifier,
		Host:          fakeHost{managed: true},
	})
	result, err := svc.InstallSelfUpdate()
	if err != nil {
		t.Fatal(err)
	}
	if !result.Success || !result.RestartScheduled || !strings.Contains(result.Output, "2.0.1") {
		t.Fatalf("result = %+v", result)
	}
	if !marker.written || !notifier.restarting {
		t.Fatalf("marker=%+v notifier=%+v", marker, notifier)
	}
	if states.state.Self.Available || states.state.Self.Current != "2.0.1" {
		t.Fatalf("saved state = %+v", states.state)
	}
	select {
	case <-restarted:
	case <-time.After(2 * time.Second):
		t.Fatal("updater restart was not scheduled")
	}
}

func TestInstallSelfUpdateErrors(t *testing.T) {
	if result, _ := New(Dependencies{}).InstallSelfUpdate(); !strings.Contains(result.Error, "not configured") {
		t.Fatalf("unconfigured result = %+v", result)
	}
	result, _ := New(Dependencies{
		SelfInstaller: &fakeInstaller{release: &SelfRelease{Version: "2.0.1"}, downloadErr: errors.New("download failed")},
	}).InstallSelfUpdate()
	if result.Success || !strings.Contains(result.Error, "download failed") {
		t.Fatalf("download error result = %+v", result)
	}
	result, _ = New(Dependencies{
		SelfInstaller: &fakeInstaller{},
	}).InstallSelfUpdate()
	if result.Success || !strings.Contains(result.Error, "no Tachograph update") {
		t.Fatalf("no release result = %+v", result)
	}
}
