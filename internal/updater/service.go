package updater

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"
)

const selfCheckTimeout = 30 * time.Second

// SelfRelease describes an available Tachograph release.
type SelfRelease struct {
	Version string
}

// SelfInstaller drives the native Wails updater for Tachograph itself.
type SelfInstaller interface {
	Check(ctx context.Context) (*SelfRelease, error)
	DownloadAndInstall(ctx context.Context) error
	Restart(ctx context.Context) error
}

// ReopenMarker persists the GUI reopen request across a self-update restart.
type ReopenMarker interface {
	Write() error
	Clear()
}

// SelfUpdateNotifier reports self-update lifecycle events to the tray supervisor.
type SelfUpdateNotifier interface {
	UpdaterRestarting()
	UpdaterRestartFailed()
}

// TrayEnvironment exposes whether this GUI process is owned by the tray.
type TrayEnvironment interface {
	TrayManaged() bool
}

// SelfUpdateResult is returned by InstallSelfUpdate.
type SelfUpdateResult struct {
	Success          bool     `json:"success"`
	Output           string   `json:"output"`
	Error            string   `json:"error,omitempty"`
	Warnings         []string `json:"warnings,omitempty"`
	RestartScheduled bool     `json:"restartScheduled"`
}

// Dependencies are the outgoing boundaries wired into the update service.
type Dependencies struct {
	Releases      ReleaseChecker
	Versions      VersionVerifier
	States        StateRepository
	Version       string
	SelfInstaller SelfInstaller
	ReopenMarker  ReopenMarker
	Notifier      SelfUpdateNotifier
	Host          TrayEnvironment
	Now           func() time.Time
}

// Service performs and caches periodic update checks and installs self updates.
type Service struct {
	releases      ReleaseChecker
	versions      VersionVerifier
	states        StateRepository
	version       string
	selfInstaller SelfInstaller
	reopenMarker  ReopenMarker
	notifier      SelfUpdateNotifier
	host          TrayEnvironment
	now           func() time.Time
}

// New creates the update service around its dependencies.
func New(deps Dependencies) *Service {
	return &Service{
		releases:      deps.Releases,
		versions:      deps.Versions,
		states:        deps.States,
		version:       deps.Version,
		selfInstaller: deps.SelfInstaller,
		reopenMarker:  deps.ReopenMarker,
		notifier:      deps.Notifier,
		host:          deps.Host,
		now:           deps.Now,
	}
}

// Version returns the running application version used for checks.
func (s *Service) Version() string {
	return s.version
}

// CanInstall reports whether a native self-installer is bound.
func (s *Service) CanInstall() bool {
	return s != nil && s.selfInstaller != nil
}

func (s *Service) currentTime() time.Time {
	if s.now != nil {
		return s.now()
	}

	return time.Now()
}

// LoadState reads the cached update state reconciled against the running
// version; a missing or invalid file is empty state.
func (s *Service) LoadState() State {
	if s == nil {
		return State{}
	}
	state := State{}
	if s.states != nil {
		state = s.states.Load()
	}
	state.LastError = compactProblem(state.LastError)
	state = state.Reconciled(s.version)

	return state
}

// SaveState persists the cached update state.
func (s *Service) SaveState(state State) error {
	if s == nil || s.states == nil {
		return nil
	}

	return s.states.Save(state)
}

// Check performs a full update check and persists the result.
func (s *Service) Check(ctx context.Context) State {
	state := State{
		LastCheck: s.currentTime().UTC(),
		Self:      SelfStatus{Current: s.version},
	}
	var problems []string
	selfCtx, cancelSelf := context.WithTimeout(ctx, selfCheckTimeout)
	defer cancelSelf()
	if s.versions != nil {
		state.Self.ReleaseVerified = s.versions.VersionExists(selfCtx, s.version)
	}
	if s.releases != nil {
		release, err := s.releases.Check(selfCtx, s.version)
		if err != nil {
			problems = append(problems, compactProblem(err.Error()))
		} else if release != nil {
			state.Self.Available = true
			state.Self.Version = release.Version
			state.Self.Notes = release.Notes
			state.Self.AssetName = release.AssetName
			state.Self.ReleaseURL = release.ReleaseURL
			if !release.PublishedAt.IsZero() {
				state.Self.PublishedAt = release.PublishedAt.UTC().Format(time.RFC3339)
			}
		}
	}
	if len(problems) > 0 {
		state.LastError = strings.Join(problems, "; ")
	}
	if s.states != nil {
		if err := s.states.Save(state); err != nil {
			log.Printf("save update state: %v", err)
		}
	}

	return state
}

// CheckIfDue runs Check when forced or when the last check is at least the
// configured interval old.
func (s *Service) CheckIfDue(ctx context.Context, force bool) (State, bool) {
	if !force {
		current := s.LoadState()
		if !Due(current.LastCheck, s.currentTime()) {
			return current, false
		}
	}

	return s.Check(ctx), true
}

// InstallSelfUpdate downloads and stages the latest Tachograph release, then
// hands off to the updater helper to swap the binary or .app bundle and
// relaunch Tachograph.
func (s *Service) InstallSelfUpdate() (SelfUpdateResult, error) {
	if s == nil || s.selfInstaller == nil {
		return SelfUpdateResult{Error: ErrNotConfigured.Error()}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	state := s.LoadState()
	result := SelfUpdateResult{}
	release, err := s.selfInstaller.Check(ctx)
	if err != nil {
		result.Error = err.Error()

		return result, nil
	}
	if release == nil {
		result.Error = "no Tachograph update is available"

		return result, nil
	}
	if err := s.selfInstaller.DownloadAndInstall(ctx); err != nil {
		result.Error = err.Error()

		return result, nil
	}
	result.Success = true
	result.Output = fmt.Sprintf("Tachograph %s installed. Restarting…", release.Version)
	result.RestartScheduled = true
	state.Self.Available = false
	state.Self.Version = ""
	state.Self.Current = release.Version
	state.Self.ReleaseVerified = true
	if err := s.SaveState(state); err != nil {
		log.Printf("save update state: %v", err)
	}
	if s.reopenMarker != nil {
		if err := s.reopenMarker.Write(); err != nil {
			log.Printf("write updater reopen marker: %v", err)
			result.Warnings = append(result.Warnings, fmt.Sprintf("reopen marker: %v", err))
		}
	}
	trayManaged := s.host != nil && s.host.TrayManaged()
	if trayManaged && s.notifier != nil {
		s.notifier.UpdaterRestarting()
	}
	go func() {
		// Let the in-flight Wails call return its result before quitting.
		time.Sleep(350 * time.Millisecond)
		if err := s.selfInstaller.Restart(context.Background()); err != nil {
			log.Printf("restart Tachograph after update: %v", err)
			if s.reopenMarker != nil {
				s.reopenMarker.Clear()
			}
			if trayManaged && s.notifier != nil {
				s.notifier.UpdaterRestartFailed()
			}
		}
	}()

	return result, nil
}
