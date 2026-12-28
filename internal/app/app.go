// Package app is the desktop composition root: configuration, HTTP server, tray
// and the lifecycle that ties them together.
package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/TheFranconianCoder/tachograph/internal/difft"
	"github.com/TheFranconianCoder/tachograph/internal/discovery"
	"github.com/TheFranconianCoder/tachograph/internal/gitflow"
	"github.com/TheFranconianCoder/tachograph/internal/history"
	"github.com/TheFranconianCoder/tachograph/internal/lifecycle"
	"github.com/TheFranconianCoder/tachograph/internal/recorder"
	"github.com/TheFranconianCoder/tachograph/internal/shellenv"
	"github.com/TheFranconianCoder/tachograph/internal/snapshotgate"
	"github.com/TheFranconianCoder/tachograph/internal/updater"
	"github.com/TheFranconianCoder/tachograph/internal/version"
	"github.com/TheFranconianCoder/tachograph/internal/watcher"
)

const scanInterval = 2 * time.Minute

// Options configures how the app is started.
type Options struct {
	Headless bool
	NoOpen   bool
	// Dev runs the in-process GUI backend used by the Wails development loop.
	// It skips autostart writes and tray integration.
	Dev bool
	// Socket makes the app listen on a Unix domain socket instead of the
	// configured loopback TCP port. It is the Portier mode.
	Socket string
	// SkipShellEnv skips the login-shell PATH lookup. Development launches
	// already start from an interactive shell and must not block on a slow or
	// noisy rc file.
	SkipShellEnv bool
}

// App is the running desktop application.
type App struct {
	cfg          Config
	cfgPath      string
	log          *slog.Logger
	opts         Options
	historyStore *history.Store
	gitEngine    *gitflow.Engine
	operations   *gitflow.Manager
	gate         *snapshotgate.Gate
	supervisor   *recorder.Supervisor
	watchers     *watcher.Manager
	tray         *trayIcon
	updates      *updater.Service
	updateMu     sync.Mutex
	updateMenu   func()

	statusMu    sync.Mutex
	statusTimer *time.Timer
	sinkMu      sync.RWMutex
	statusSink  func(Status)
	showWindow  func()

	watcherEngine string

	compaction         history.RetentionOptions
	compactionEnabled  bool
	compactionInterval time.Duration

	mu        sync.RWMutex
	projects  []ProjectStatus
	scanning  bool
	lastScan  time.Time
	scanError string

	activityMu sync.Mutex
	activity   map[string]activityEntry

	dirty *dirtyState

	watchMu        sync.Mutex
	watchGroups    map[string]*watchGroup
	lastActive     map[string]time.Time
	stateDirty     bool
	statePath      string
	hibernateAfter time.Duration
	initialScan    bool

	started time.Time
	addr    string
	server  *http.Server
	quit    chan struct{}
	once    sync.Once
}

// shellEnvOptOut disables the login-shell PATH lookup when set to 0, false, no or off.
const shellEnvOptOut = "TACHOGRAPH_SHELL_ENV"

// New creates an app from an already loaded configuration.
func New(cfg Config, cfgPath string, opts Options, log *slog.Logger) (*App, error) {
	if log == nil {
		log = slog.Default()
	}

	// Take the PATH of the login shell before resolving any tool. Git hooks run
	// lefthook, which runs task, which runs go and pnpm; a launcher start has none of
	// those on its PATH even though a terminal has (see ADR 0003).
	if !opts.SkipShellEnv {
		if path, ok := shellenv.Resolve(shellEnvOptOut); ok && path != os.Getenv("PATH") {
			if err := os.Setenv("PATH", path); err != nil {
				log.Warn("cannot adopt the login shell PATH", "err", err)
			} else {
				log.Info("PATH adopted from the login shell", "path", path)
			}
		}
	}

	historyRoot := cfg.History.Root
	if historyRoot == "" {
		var err error
		historyRoot, err = history.DefaultRoot()
		if err != nil {
			return nil, fmt.Errorf("resolve history root: %w", err)
		}
	}

	historyStore := history.New(historyRoot)
	historyStore.Diff = difft.Resolve(cfg.Diff.Tool, cfg.Diff.Path)
	historyStore.DiffTabWidth = cfg.Diff.TabWidth
	lastActive, persistedActivity := loadActivityState(log)
	if historyStore.Diff.Enabled() {
		log.Info("diff renderer enabled", "tool", historyStore.Diff.Name, "binary", historyStore.Diff.Path)
	} else if cfg.Diff.Tool == "difft" || cfg.Diff.Tool == "delta" {
		log.Warn("configured diff tool was not found; using git diff", "tool", cfg.Diff.Tool)
	}

	instance := &App{
		cfg:          cfg,
		cfgPath:      cfgPath,
		log:          log,
		opts:         opts,
		historyStore: historyStore,
		tray:         &trayIcon{},
		projects:     []ProjectStatus{},
		quit:         make(chan struct{}),
		activity:     activityMap(persistedActivity),
		dirty:        newDirtyState(),
		watchGroups:  make(map[string]*watchGroup),
		lastActive:   lastActive,
		statePath:    activityStatePath(),
		initialScan:  true,
	}
	instance.hibernateAfter = time.Duration(cfg.Watcher.HibernateAfterMS) * time.Millisecond
	cacheDir, cacheErr := gitflow.DefaultCacheDir()
	if cacheErr != nil {
		log.Warn("could not resolve the Git graph cache; history will not be cached", "err", cacheErr)
		cacheDir = ""
	}
	gitTimeout, timeoutErr := time.ParseDuration(cfg.Git.Timeout)
	if timeoutErr != nil || gitTimeout <= 0 {
		gitTimeout = gitflow.DefaultTimeout
	}
	instance.gitEngine = gitflow.NewEngine(gitflow.Options{
		Diff:        historyStore.Diff,
		TabWidth:    cfg.Diff.TabWidth,
		CacheDir:    cacheDir,
		Timeout:     gitTimeout,
		OutputLimit: cfg.Git.OutputLimit,
	})
	instance.gate = snapshotgate.New()
	compaction, compactionInterval, err := compactionOptions(cfg.History.Compaction)
	if err != nil {
		return nil, err
	}
	instance.compaction = compaction
	instance.compactionEnabled = cfg.History.Compaction.Enabled
	instance.compactionInterval = compactionInterval
	engine, binary, err := resolveWatcher(cfg.Watcher)
	if err != nil {
		return nil, err
	}
	instance.watcherEngine = engine
	instance.supervisor = recorder.New(recorder.Options{
		Interval:    time.Duration(cfg.Watcher.PollIntervalMS) * time.Millisecond,
		MaxInterval: time.Duration(cfg.Watcher.PollIntervalMaxMS) * time.Millisecond,
		Workers:     cfg.Watcher.Workers,
		Log:         log,
		Gate:        instance.gate,
		OnEvent:     instance.recordRecorderEvent,
	})
	instance.operations = gitflow.NewManager(gitflow.ManagerOptions{
		Gate:         instance.gate,
		PreviewLimit: cfg.Git.OutputPreviewLimit,
		DetailLimit:  cfg.Git.OutputLimit,
		OnChange:     instance.notifyStatus,
		OnFinish: func(operation gitflow.Operation) {
			if operation.Worktree == "" {
				return
			}
			switch operation.Kind {
			case "commit", "amend", "merge", "merge-abort", "squash", "squash-abort", "combine", "fetch", "pull", "push":
			default:
				return
			}
			instance.dirty.wakeUp()
			if operation.State != gitflow.OperationSucceeded {
				return
			}
			switch operation.Kind {
			case "pull", "commit", "amend", "merge", "merge-abort", "squash", "squash-abort", "combine":
				instance.supervisor.Trigger(operation.Worktree)
			}
		},
	})
	if engine == "watchexec" {
		instance.watchers = watcher.NewManager(watcher.Options{
			Binary:   binary,
			Debounce: time.Duration(cfg.Watcher.DebounceMS) * time.Millisecond,
			Ignore:   cfg.Watcher.Ignore,
			Log:      log,
			OnChange: instance.supervisor.Trigger,
			OnState:  instance.watchStateChanged,
		})
		log.Info("watchexec trigger enabled", "binary", binary)
	} else {
		reason := "watchexec not found"
		if cfg.Watcher.Engine == "poll" {
			reason = "configured"
		}
		log.Info("polling trigger active", "reason", reason)
	}

	return instance, nil
}

// resolveWatcher picks the trigger engine and the watchexec binary. Auto uses
// watchexec when it can be found and polling otherwise.
func resolveWatcher(cfg WatcherConfig) (string, string, error) {
	binary := watcher.Resolve(cfg.WatchexecPath)
	switch cfg.Engine {
	case "watchexec":
		if binary == "" {
			return "", "", fmt.Errorf("watcher.engine is watchexec but no watchexec binary was found; install watchexec, set watcher.watchexecPath, or use watcher.engine: poll")
		}

		return "watchexec", binary, nil
	case "poll":
		return "poll", "", nil
	default:
		if binary != "" {
			return "watchexec", binary, nil
		}

		return "poll", "", nil
	}
}

// socketAccepts reports whether a live listener answers on path. A stale
// socket file from a crashed process is left for the new listener to replace.
func socketAccepts(path string) bool {
	dialer := net.Dialer{Timeout: 250 * time.Millisecond}
	conn, err := dialer.DialContext(context.Background(), "unix", path)
	if err != nil {
		return false
	}
	//nolint:errcheck // closing the probe connection has no recovery path
	_ = conn.Close()

	return true
}

// Run starts the headless control service and blocks until the process is
// asked to stop. Desktop launches use RunTray instead.
func (a *App) Run(ctx context.Context) error {
	a.opts.Headless = true
	a.opts.NoOpen = true
	if a.opts.Socket != "" {
		lock, err := acquireInstanceLock(a.opts.Socket + ".lock")
		if err != nil {
			if errors.Is(err, errInstanceLocked) {
				return fmt.Errorf("socket %s is already in use: %w", a.opts.Socket, err)
			}

			return fmt.Errorf("lock socket %s: %w", a.opts.Socket, err)
		}
		defer lock.release()
		if socketAccepts(a.opts.Socket) {
			return fmt.Errorf("socket %s is already in use by another tachograph instance", a.opts.Socket)
		}
	}
	serveErr, err := a.start(ctx)
	if err != nil {
		return err
	}
	select {
	case <-ctx.Done():
	case <-a.quit:
	case err := <-serveErr:
		a.shutdown()

		return err
	}
	a.shutdown()

	return nil
}

func (a *App) start(ctx context.Context) (chan error, error) {
	a.started = time.Now()
	if err := WriteDefaultConfig(a.cfgPath, a.cfg); err != nil {
		a.log.Warn("could not write default config", "err", err)
	}
	switch {
	case a.opts.Socket != "":
		a.disableAutostartEntry()
	case !a.opts.Dev:
		a.syncAutostart()
	}

	var (
		listener net.Listener
		err      error
		url      string
	)
	var listenConfig net.ListenConfig
	if a.opts.Socket != "" {
		if removeErr := os.Remove(a.opts.Socket); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			return nil, fmt.Errorf("remove stale socket %s: %w", a.opts.Socket, removeErr)
		}
		if mkErr := os.MkdirAll(filepath.Dir(a.opts.Socket), 0o700); mkErr != nil {
			return nil, fmt.Errorf("create socket directory: %w", mkErr)
		}
		listener, err = listenConfig.Listen(ctx, "unix", a.opts.Socket)
		if err != nil {
			return nil, fmt.Errorf("listen on %s: %w", a.opts.Socket, err)
		}
		if chmodErr := os.Chmod(a.opts.Socket, 0o600); chmodErr != nil {
			//nolint:errcheck // closing the listener after a chmod failure has no recovery path
			_ = listener.Close()

			return nil, fmt.Errorf("protect socket %s: %w", a.opts.Socket, chmodErr)
		}
		a.addr = "unix:" + a.opts.Socket
		url = a.addr
	} else {
		listener, err = listenConfig.Listen(ctx, "tcp", fmt.Sprintf("127.0.0.1:%d", a.cfg.Server.Port))
		if err != nil {
			return nil, fmt.Errorf("listen on 127.0.0.1:%d: %w", a.cfg.Server.Port, err)
		}
		a.addr = listener.Addr().String()
		url = a.uiURL()
	}
	a.server = &http.Server{
		Handler:           a.handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() {
		if err := a.server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
	}()

	go a.scanLoop(ctx)
	go a.worktreeWatchLoop(ctx)
	go a.supervisor.Run(ctx)
	go a.dirtyLoop(ctx)
	go a.hibernateLoop(ctx)
	go a.flushActivityLoop(ctx)
	go a.compactionLoop(ctx)

	a.log.Info("tachograph control service is listening", "url", url, "version", version.String())

	return serveErr, nil
}

func (a *App) scanLoop(ctx context.Context) {
	if err := a.Scan(ctx); err != nil {
		a.log.Warn("initial scan failed", "err", err)
	}
	ticker := time.NewTicker(scanInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := a.Scan(ctx); err != nil {
				a.log.Warn("scan failed", "err", err)
			}
		}
	}
}

// Scan merges two sources: the existing history stores (so known projects are
// visible immediately, even without a root) and a fresh discovery scan below
// the configured roots (so new projects and worktrees appear automatically).
func (a *App) Scan(ctx context.Context) error {
	a.mu.Lock()
	if a.scanning {
		a.mu.Unlock()

		return nil
	}
	a.scanning = true
	roots := append([]string(nil), a.cfg.Roots...)
	patterns := append([]string(nil), a.cfg.Worktrees.Patterns...)
	actions := append([]LifecycleAction(nil), a.cfg.Worktrees.OnCreate...)
	a.scanError = ""
	a.mu.Unlock()
	a.notifyStatus()

	started := time.Now()
	var scanErrors []error

	projectsByKey := make(map[string]*ProjectStatus)
	activePaths := make(map[string]bool)
	type worktreeLocation struct {
		projectKey string
		index      int
	}
	worktreeLocations := make(map[string]worktreeLocation)

	ensureProject := func(key, name, commonDir, mainWorktree string) *ProjectStatus {
		if existing, ok := projectsByKey[key]; ok {
			if existing.Name == "" {
				existing.Name = name
			}
			if existing.CommonDir == "" {
				existing.CommonDir = commonDir
			}
			if existing.MainWorktree == "" {
				existing.MainWorktree = mainWorktree
			}

			return existing
		}
		project := &ProjectStatus{
			Name:         name,
			CommonDir:    commonDir,
			MainWorktree: mainWorktree,
			Worktrees:    []WorktreeStatus{},
		}
		projectsByKey[key] = project

		return project
	}

	addWorktree := func(key string, project *ProjectStatus, worktree WorktreeStatus) {
		if worktree.Path == "" {
			return
		}
		if _, ok := worktreeLocations[worktree.Path]; ok {
			return
		}
		project.Worktrees = append(project.Worktrees, worktree)
		worktreeLocations[worktree.Path] = worktreeLocation{
			projectKey: key,
			index:      len(project.Worktrees) - 1,
		}
	}

	buildStatus := func(recorder *history.Recorder, mapped []lifecycle.Action, hash string, configErr error) WorktreeStatus {
		status := WorktreeStatus{
			ID:          recorder.Worktree.ID,
			Path:        recorder.Worktree.Path,
			Branch:      recorder.Worktree.Branch,
			Head:        recorder.Worktree.Head,
			HistoryRepo: recorder.HistoryRepo,
			Placeholder: recorder.Placeholder,
			State:       "ready",
		}
		setupErr := configErr
		if len(mapped) > 0 {
			setup, err := lifecycle.Apply(ctx, recorder, lifecycle.Options{
				Actions: mapped,
				Hash:    hash,
				Log:     a.log,
			})
			if err != nil {
				setupErr = err
			} else {
				status.Setup = setupLabel(setup)
				status.SetupState = "ok"
			}
		} else {
			status.SetupState = "none"
		}
		if setupErr != nil {
			status.State = "setup-error"
			status.SetupState = "error"
			status.Error = setupErr.Error()
		}

		return status
	}

	// Existing history stores first: they are the durable registry and make the
	// UI useful before any root has been configured.
	known, err := a.historyStore.List(ctx)
	if err != nil {
		scanErrors = append(scanErrors, err)
		a.log.Warn("history store scan failed", "err", err)
	}
	for _, entry := range known {
		// A worktree that no longer exists must not linger as a "missing" card.
		// Remove its placeholder from the history store; the history branch stays,
		// so recreating the worktree at the same path resumes its snapshots.
		if _, err := os.Stat(entry.Path); err != nil {
			a.supervisor.Remove(entry.Path)
			a.forgetWorktree(entry.Path)
			if err := a.historyStore.RemoveWorktree(ctx, entry); err != nil {
				a.log.Warn("could not remove deleted worktree", "path", entry.Path, "err", err)
			} else {
				a.log.Info("removed deleted worktree", "path", entry.Path)
			}

			continue
		}

		key := entry.CommonDir
		if key == "" {
			key = "history:" + entry.ProjectDir
		}
		project := ensureProject(key, projectNameFromDir(entry.ProjectDir), entry.CommonDir, mainWorktreeFromCommonDir(entry.CommonDir))
		if project.HistoryRepo == "" {
			project.HistoryRepo = filepath.Join(a.historyStore.Root, entry.ProjectDir, "repo")
		}
		status := WorktreeStatus{
			ID:          entry.ID,
			Path:        entry.Path,
			Branch:      entry.Branch,
			HistoryRepo: filepath.Join(a.historyStore.Root, entry.ProjectDir, "repo"),
			Placeholder: filepath.Join(a.historyStore.Root, entry.ProjectDir, "worktrees", entry.WorktreeDir),
			State:       "ready",
		}
		if entry.SetupHash != "" {
			status.Setup = "setup ok"
			status.SetupState = "ok"
		} else {
			status.SetupState = "none"
		}

		recorder := a.historyStore.RecorderFromKnown(entry)
		if err := recorder.BackfillInitialization(ctx); err != nil {
			a.log.Debug("could not backfill initialization baseline", "path", entry.Path, "err", err)
		}
		if !a.supervisor.Has(entry.Path) {
			summary, err := recorder.Summary(ctx)
			if err != nil {
				a.log.Debug("history summary unavailable", "path", entry.Path, "err", err)
			}
			a.observeLastSnapshot(entry.Path, summary.LastSnapshot)
			a.supervisor.Set(entry.Path, recorder)
			a.supervisor.Seed(entry.Path, summary.Snapshots, summary.LastSnapshot, summary.LastHash)
		}
		if recorder.Initializing() {
			a.supervisor.Trigger(entry.Path)
		}
		activePaths[entry.Path] = true
		addWorktree(key, project, status)
	}

	// Publish the known projects before discovery. A slow root scan must not keep
	// the durable registry off the screen.
	a.mu.Lock()
	a.projects = projectList(projectsByKey)
	a.mu.Unlock()

	// Then discovery: roots contribute new projects and worktrees. Worktrees
	// already known from the history store are de-duplicated by path.
	result := discovery.Scan(ctx, roots, patterns, a.log)
	scanErrors = append(scanErrors, result.Errors...)
	for _, project := range result.Projects {
		key := project.CommonDir
		if key == "" {
			key = "name:" + project.Name
		}
		status := ensureProject(key, project.Name, project.CommonDir, project.MainWorktree)

		// The repository-local config is read lazily: only a project with a new
		// worktree needs it, and a broken file should not turn every scan into an
		// error report.
		var (
			projectMapped []lifecycle.Action
			projectHash   string
			projectErr    error
			projectLoaded bool
		)
		loadProjectSetup := func() {
			if projectLoaded {
				return
			}
			projectLoaded = true
			projectActions, err := loadProjectActions(project.MainWorktree)
			projectErr = err
			if err != nil {
				scanErrors = append(scanErrors, fmt.Errorf("project config in %s: %w", project.MainWorktree, err))
				projectActions = nil
			}
			combined := mergeLifecycleActions(actions, projectActions)
			projectMapped = mapActions(combined)
			projectHash = actionsHash(combined)
		}

		for _, worktree := range project.Worktrees {
			if location, ok := worktreeLocations[worktree.Path]; ok {
				activePaths[worktree.Path] = true
				if existing, ok := projectsByKey[location.projectKey]; ok && location.index < len(existing.Worktrees) {
					if worktree.Branch != "" {
						existing.Worktrees[location.index].Branch = worktree.Branch
					}
					if worktree.Head != "" {
						existing.Worktrees[location.index].Head = worktree.Head
					}
				}

				continue
			}
			recorder, err := a.historyStore.Ensure(ctx, worktree.Path)
			if err != nil {
				a.supervisor.Remove(worktree.Path)
				addWorktree(key, status, WorktreeStatus{
					Path:   worktree.Path,
					Branch: worktree.Branch,
					Head:   worktree.Head,
					State:  "error",
					Error:  err.Error(),
				})

				continue
			}
			if status.HistoryRepo == "" {
				status.HistoryRepo = recorder.HistoryRepo
			}
			if !a.supervisor.Has(recorder.Worktree.Path) {
				summary, err := recorder.Summary(ctx)
				if err != nil {
					a.log.Debug("history summary unavailable", "path", recorder.Worktree.Path, "err", err)
				}
				a.observeLastSnapshot(recorder.Worktree.Path, summary.LastSnapshot)
				a.supervisor.Set(recorder.Worktree.Path, recorder)
				a.supervisor.Seed(recorder.Worktree.Path, summary.Snapshots, summary.LastSnapshot, summary.LastHash)
			}
			// A worktree that needed a new history store is new to the app:
			// treat it as active so its watcher starts immediately.
			a.markActive(recorder.Worktree.Path, time.Now())
			activePaths[recorder.Worktree.Path] = true
			loadProjectSetup()
			worktreeStatus := buildStatus(recorder, projectMapped, projectHash, projectErr)
			addWorktree(key, status, worktreeStatus)
			if recorder.Initializing() {
				a.supervisor.Trigger(recorder.Worktree.Path)
			}
		}
	}

	a.supervisor.Retain(activePaths)
	a.updateWatchGroups(projectsByKey)
	a.initialScan = false

	projects := projectList(projectsByKey)
	if a.gitEngine != nil {
		for index := range projects {
			if projects[index].MainWorktree == "" {
				continue
			}
			urls, err := a.gitEngine.RemoteURLs(ctx, projects[index].MainWorktree)
			if err != nil {
				a.log.Debug("could not read remote URLs", "project", projects[index].Name, "err", err)

				continue
			}
			projects[index].RemoteURLs = urls
		}
	}

	errorsText := ""
	if len(scanErrors) > 0 {
		parts := make([]string, 0, len(scanErrors))
		for _, err := range scanErrors {
			a.log.Warn("scan error", "err", err)
			parts = append(parts, err.Error())
		}
		errorsText = strings.Join(parts, "; ")
	}

	a.mu.Lock()
	a.projects = projects
	a.scanning = false
	a.lastScan = time.Now()
	a.scanError = errorsText
	a.mu.Unlock()

	a.notifyStatus()
	a.dirty.wakeUp()
	a.log.Info("scan complete",
		"projects", len(projects),
		"errors", len(scanErrors),
		"duration", time.Since(started).String(),
	)

	return nil
}

func projectList(projectsByKey map[string]*ProjectStatus) []ProjectStatus {
	projects := make([]ProjectStatus, 0, len(projectsByKey))
	for _, project := range projectsByKey {
		worktrees := append([]WorktreeStatus(nil), project.Worktrees...)
		sort.Slice(worktrees, func(i, j int) bool {
			return worktrees[i].Path < worktrees[j].Path
		})
		snapshot := *project
		snapshot.Worktrees = worktrees
		projects = append(projects, snapshot)
	}
	sort.Slice(projects, func(i, j int) bool {
		if projects[i].Name == projects[j].Name {
			return projects[i].CommonDir < projects[j].CommonDir
		}

		return projects[i].Name < projects[j].Name
	})

	return projects
}

func projectNameFromDir(dir string) string {
	index := strings.LastIndex(dir, "-")
	if index > 0 && len(dir)-index-1 == 8 && isHex(dir[index+1:]) {
		return dir[:index]
	}

	return dir
}

// mainWorktreeFromCommonDir derives the main worktree from a project's common
// git directory. For a normal repository that is the parent of ".git"; bare
// repositories have no such parent and return "".
func mainWorktreeFromCommonDir(commonDir string) string {
	if filepath.Base(commonDir) != ".git" {
		return ""
	}
	parent := filepath.Dir(commonDir)
	info, err := os.Stat(parent)
	if err != nil || !info.IsDir() {
		return ""
	}

	return parent
}

func isHex(value string) bool {
	for _, r := range value {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}

	return value != ""
}

func mapActions(actions []LifecycleAction) []lifecycle.Action {
	mapped := make([]lifecycle.Action, 0, len(actions))
	for _, action := range actions {
		var item lifecycle.Action
		if action.Copy != nil {
			item.Copy = &lifecycle.CopyAction{
				Path:      action.Copy.Path,
				Optional:  action.Copy.Optional,
				Overwrite: action.Copy.Overwrite,
			}
		}
		if action.Run != nil {
			item.Run = &lifecycle.RunAction{
				Command: action.Run.Command,
				OnlyIf:  action.Run.OnlyIf,
				Timeout: action.Run.Timeout,
			}
		}
		mapped = append(mapped, item)
	}

	return mapped
}

func actionsHash(actions []LifecycleAction) string {
	data, err := json.Marshal(actions)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])[:16]
}

func setupLabel(result lifecycle.Result) string {
	if result.Skipped {
		// The setup marker is present: the actions ran when the worktree first
		// appeared and are not repeated.
		return "setup ok"
	}
	var parts []string
	if len(result.Copied) > 5 {
		parts = append(parts, fmt.Sprintf("copied %d files", len(result.Copied)))
	} else if len(result.Copied) > 0 {
		parts = append(parts, "copied "+strings.Join(result.Copied, ", "))
	}
	if len(result.Ran) > 0 {
		parts = append(parts, "ran "+strings.Join(result.Ran, ", "))
	}
	if len(parts) == 0 {
		return "setup ok"
	}

	return strings.Join(parts, "; ")
}

// uiURL is the legacy address of the headless control service. The desktop UI
// no longer opens a browser URL.
func (a *App) uiURL() string {
	return "http://" + a.addr + "/"
}

func (a *App) toggleRecording() {
	if a.supervisor.Paused() {
		a.supervisor.Resume()
		a.log.Info("recording resumed")
		a.notifyStatus()

		return
	}
	a.supervisor.Pause()
	a.log.Info("recording paused")
	a.notifyStatus()
}

// requestQuit closes the quit channel exactly once.
func (a *App) requestQuit() {
	a.once.Do(func() { close(a.quit) })
}

// shutdown stops background writers and the headless control server.
func (a *App) shutdown() {
	a.saveActivityState()
	if a.watchers != nil {
		a.watchers.Close()
	}
	if a.operations != nil {
		a.operations.Close()
	}
	if a.server == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := a.server.Shutdown(ctx); err != nil {
		a.log.Warn("server shutdown failed", "err", err)
	}
}
