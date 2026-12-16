// Command tachograph is the desktop application and its CLI. Launching it (or
// `app`) starts the tray and the local service; the other verbs are clients of
// the running instance.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/TheFranconianCoder/tachograph/internal/app"
	"github.com/TheFranconianCoder/tachograph/internal/history"
	"github.com/TheFranconianCoder/tachograph/internal/portier"
	"github.com/TheFranconianCoder/tachograph/internal/shell"
	"github.com/TheFranconianCoder/tachograph/internal/tui"
)

func main() {
	root := newRootCmd()
	root.SetArgs(normalizeFlags(os.Args[1:]))
	if err := root.Execute(); err != nil {
		var exit *shell.ExitError
		if errors.As(err, &exit) {
			os.Exit(exit.Code)
		}
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

var activeConfigPath string

func loadCLIConfig(cfgPath string, port int) (app.Config, error) {
	if err := requireConfigPath(); err != nil {
		return app.Config{}, err
	}
	activeConfigPath = cfgPath
	cfg, err := app.LoadConfig(cfgPath)
	if err != nil {
		return app.Config{}, err
	}
	if port != 0 {
		cfg.Server.Port = port
	}
	return cfg, nil
}

func runInstall(opts installOptions, defaultConfig string) error {
	if opts.mode != "lazy" && opts.mode != "eager" {
		return errors.New("mode must be lazy or eager")
	}
	cfg, err := app.LoadConfig(defaultConfig)
	if err != nil {
		return err
	}
	if cfg.Autostart {
		fmt.Fprintln(os.Stderr, "warning: tachograph autostart is enabled; disable it so Portier is the only login instance")
	}
	if standaloneRunning(cfg) {
		return errors.New("tachograph is running standalone; stop it first, then install again")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if !opts.mise && portier.IsVersionedPath(exe) {
		fmt.Fprintln(os.Stderr, "warning: this binary lives in a versioned mise path; use --mise so updates follow")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	status, state, err := portier.Register(ctx, portier.RegisterConfig{
		Config:   defaultConfig,
		Name:     opts.name,
		Mode:     opts.mode,
		Exe:      exe,
		Mise:     opts.mise,
		MiseTool: opts.miseTool,
		MiseDir:  opts.miseDir,
		MiseBin:  opts.miseBin,
		Open:     !opts.noOpen,
	})
	if err != nil {
		if state.Origin != "" {
			fmt.Printf("tachograph registered as %q, but it is not ready\n  origin: %s\n  open:   http://%s/\n  error:  %v\n", state.Name, state.Origin, state.Origin, err)
			fmt.Println("  (the browser shows the failure; check `portier logs`, then reinstall)")
		}
		return err
	}
	fmt.Printf("tachograph registered as %q\n  origin: %s\n  state:  %s\n", state.Name, state.Origin, status.State)
	if status.Runner == "mise" {
		fmt.Printf("  runner: mise (%s)\n", status.MiseTool)
	}
	fmt.Printf("  open:   http://%s/\n", state.Origin)
	fmt.Println("  (the standalone 127.0.0.1:9211 URL and its installed PWA are a different origin)")
	return nil
}

func runUninstall(name, configPath string) error {
	registered := name
	if state, err := portier.ReadState(configPath); err == nil && registered == "" {
		registered = state.Name
	}
	if registered == "" {
		registered = "tachograph"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := portier.Unregister(ctx, registered); err != nil {
		return err
	}
	if err := portier.RemoveState(configPath); err != nil {
		return err
	}
	fmt.Printf("tachograph unregistered as %q\n", registered)
	return nil
}

func runRestart(name, configPath string) error {
	registered := name
	if state, err := portier.ReadState(configPath); err == nil && registered == "" {
		registered = state.Name
	}
	if registered == "" {
		registered = "tachograph"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := portier.Restart(ctx, registered); err != nil {
		return err
	}
	fmt.Printf("tachograph restarted as %q\n", registered)
	return nil
}

func standaloneRunning(cfg app.Config) bool {
	client := &http.Client{Timeout: time.Second}
	response, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/api/v1/health", cfg.Server.Port))
	if err != nil {
		return false
	}
	defer func() { _ = response.Body.Close() }()
	return response.StatusCode == http.StatusOK
}

func runApp(opts appOptions, defaultConfig string) error {
	cfg, err := loadCLIConfig(defaultConfig, opts.port)
	if err != nil {
		return err
	}

	level := slog.LevelInfo
	if opts.debug {
		level = slog.LevelDebug
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(logger)

	socketPath := strings.TrimSpace(opts.socket)
	headless := opts.headless
	noOpen := opts.noOpen
	if socketPath != "" {
		headless = true
		noOpen = true
	}
	instance, err := app.New(cfg, defaultConfig, app.Options{
		Headless: headless,
		NoOpen:   noOpen,
		Socket:   socketPath,
	}, logger)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return instance.Run(ctx)
}

func runOpen(defaultConfig string, port int) error {
	cfg, err := loadCLIConfig(defaultConfig, port)
	if err != nil {
		return err
	}
	base, _, err := serviceURL(defaultConfig, cfg)
	if err != nil {
		return fmt.Errorf("portier status: %w", err)
	}
	return app.OpenUI(strings.TrimRight(base, "/") + "/")
}

func runStatus(defaultConfig string, port int) error {
	cfg, err := loadCLIConfig(defaultConfig, port)
	if err != nil {
		return err
	}
	configPath := defaultConfig
	base, registration, err := serviceURL(configPath, cfg)
	if err != nil {
		return fmt.Errorf("portier status: %w", err)
	}
	if registration != nil {
		fmt.Fprintf(os.Stderr, "portier origin: %s (%s)\n", registration.Origin, registration.State)
	}
	if registration != nil && registration.State != "ready" {
		return fmt.Errorf("tachograph is %s behind portier at %s; open the PWA or run tachograph restart", registration.State, registration.Origin)
	}

	client := &http.Client{Timeout: 3 * time.Second}
	response, err := client.Get(strings.TrimRight(base, "/") + "/api/v1/status")
	if err != nil {
		return fmt.Errorf("tachograph is not running: %w", err)
	}
	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	if err != nil {
		return fmt.Errorf("read status response: %w", err)
	}
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("status returned %s: %s", response.Status, strings.TrimSpace(string(body)))
	}

	var payload any
	if err := json.Unmarshal(body, &payload); err != nil {
		fmt.Println(string(body))
		return nil
	}
	pretty, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		fmt.Println(string(body))
		return nil
	}
	fmt.Println(string(pretty))
	return nil
}

func serviceBase(configPath string) (string, *portier.AppStatus, error) {
	state, err := portier.ReadState(configPath)
	if err != nil {
		return "", nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	status, err := portier.Status(ctx, state.Name)
	if err != nil {
		return "", nil, err
	}
	return "http://" + status.Origin, &status, nil
}

func serviceURL(configPath string, cfg app.Config) (string, *portier.AppStatus, error) {
	base, registration, err := serviceBase(configPath)
	if err != nil {
		return "", nil, err
	}
	if base != "" {
		return base, registration, nil
	}
	return fmt.Sprintf("http://127.0.0.1:%d", cfg.Server.Port), nil, nil
}

func runHistory(subcommand string, opts historyOptions, path, configPath string) error {
	if err := requireConfigPath(); err != nil {
		return err
	}

	level := slog.LevelInfo
	if opts.debug {
		level = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})))

	root := opts.dataDir
	if root == "" {
		cfg, err := app.LoadConfig(configPath)
		if err != nil {
			return err
		}
		root = cfg.History.Root
	}
	if root == "" {
		var err error
		root, err = history.DefaultRoot()
		if err != nil {
			return err
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	store := history.New(root)
	recorder, err := store.Ensure(ctx, path)
	if err != nil {
		return err
	}

	switch subcommand {
	case "init":
		fmt.Printf("project:     %s (%s)\n", recorder.Project.Name, recorder.Project.ID)
		fmt.Printf("worktree:    %s (%s)\n", recorder.Worktree.Path, recorder.Worktree.ID)
		fmt.Printf("branch:      %s\n", recorder.Worktree.HistoryBranch)
		fmt.Printf("history:     %s\n", recorder.HistoryRepo)
		fmt.Printf("placeholder: %s\n", recorder.Placeholder)
		return nil
	case "snapshot":
		snapshot, err := recorder.Snapshot(ctx)
		if errors.Is(err, history.ErrNoChanges) {
			fmt.Println("no changes")
			return nil
		}
		if err != nil {
			return err
		}
		fmt.Printf("%s %s\n", snapshot.Hash, snapshot.Message)
		return nil
	default:
		return fmt.Errorf("unknown history command %q", subcommand)
	}
}

func runApply(defaultConfig string, port int) error {
	cfg, err := loadCLIConfig(defaultConfig, port)
	if err != nil {
		return err
	}

	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("resolve current directory: %w", err)
	}
	payload, err := json.Marshal(map[string]string{"path": cwd})
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	base, registration, err := serviceURL(defaultConfig, cfg)
	if err != nil {
		return fmt.Errorf("portier status: %w", err)
	}
	if registration != nil && registration.State != "ready" {
		return fmt.Errorf("tachograph is %s behind portier at %s; open the PWA or run tachograph restart", registration.State, registration.Origin)
	}
	url := strings.TrimRight(base, "/") + "/api/v1/lifecycle/apply"
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 2 * time.Minute}
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("tachograph is not running: %w", err)
	}
	defer response.Body.Close()

	body, err := io.ReadAll(response.Body)
	if err != nil {
		return fmt.Errorf("read apply response: %w", err)
	}
	if response.StatusCode != http.StatusOK {
		var failure struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(body, &failure) == nil && failure.Error != "" {
			return errors.New(failure.Error)
		}
		return fmt.Errorf("apply returned %s: %s", response.Status, strings.TrimSpace(string(body)))
	}

	var result struct {
		Worktrees int      `json:"worktrees"`
		Copied    int      `json:"copied"`
		Errors    []string `json:"errors"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return fmt.Errorf("decode apply response: %w", err)
	}

	if result.Worktrees == 0 {
		fmt.Println("no child worktrees")
	} else {
		fmt.Printf("applied copy rules to %d worktree(s), copied %d file(s)\n", result.Worktrees, result.Copied)
	}
	if len(result.Errors) > 0 {
		for _, failure := range result.Errors {
			fmt.Fprintln(os.Stderr, "  ", failure)
		}
		return fmt.Errorf("%d worktree(s) failed", len(result.Errors))
	}
	return nil
}

func runShell(defaultConfig string, port int, args []string) error {
	cfg, err := loadCLIConfig(defaultConfig, port)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	base, registration, err := serviceURL(defaultConfig, cfg)
	if err != nil {
		return fmt.Errorf("portier status: %w", err)
	}
	if registration != nil && registration.State != "ready" {
		return fmt.Errorf("tachograph is %s behind portier at %s; open the PWA or run tachograph restart", registration.State, registration.Origin)
	}
	status, err := shell.FetchURL(ctx, base)
	if err != nil {
		return err
	}
	candidates := shell.Candidates(status)
	if len(candidates) == 0 {
		return fmt.Errorf("no worktrees are registered; add a root and run a scan")
	}

	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("resolve current directory: %w", err)
	}
	current, ok := shell.Current(candidates, cwd)
	if !ok {
		return fmt.Errorf("%s is not inside a managed worktree; add a root that contains it in Tachograph", cwd)
	}
	if !current.Main {
		if current.MainWorktree == "" {
			return fmt.Errorf("%s is a linked worktree and the project has no known root worktree", cwd)
		}
		if filepath.Clean(cwd) == filepath.Clean(current.Path) {
			return fmt.Errorf("%s is a linked worktree; run tachograph shell from the root worktree %s",
				cwd, current.MainWorktree)
		}
		return fmt.Errorf("%s is inside the linked worktree %s; run tachograph shell from the root worktree %s",
			cwd, current.Path, current.MainWorktree)
	}
	children := shell.Children(candidates, current)
	if len(children) == 0 {
		return fmt.Errorf("project %q has no child worktrees; create one with git worktree add", current.Project)
	}

	query := strings.TrimSpace(strings.Join(args, " "))
	if query == "" {
		if !interactive() {
			return fmt.Errorf("child worktree is required when stdin is not a terminal; try one of:\n%s", candidateList(children))
		}
		chosen, ok, err := tui.Pick(children, "")
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		return shell.Run(chosen)
	}

	matches := shell.Match(children, query)
	switch len(matches) {
	case 0:
		return fmt.Errorf("no child worktree of project %q matches %q; try one of:\n%s", current.Project, query, candidateList(children))
	case 1:
		return shell.Run(matches[0])
	}

	if !interactive() {
		return fmt.Errorf("%q is ambiguous; try one of:\n%s", query, candidateList(matches))
	}
	chosen, ok, err := tui.Pick(children, query)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	return shell.Run(chosen)
}

// interactive reports whether the picker can take over the terminal.
func interactive() bool {
	for _, file := range []*os.File{os.Stdin, os.Stdout} {
		info, err := file.Stat()
		if err != nil || info.Mode()&os.ModeCharDevice == 0 {
			return false
		}
	}
	return true
}

func candidateList(candidates []shell.Candidate) string {
	lines := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		lines = append(lines, fmt.Sprintf("  %s  (%s)", candidate.Label(), candidate.Path))
	}
	return strings.Join(lines, "\n")
}
