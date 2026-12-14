// Command tachograph is the desktop application and its CLI. Launching it (or
// `app`) starts the tray and the local service; the other verbs are clients of
// the running instance.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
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
	"github.com/TheFranconianCoder/tachograph/internal/version"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		var exit *shell.ExitError
		if errors.As(err, &exit) {
			os.Exit(exit.Code)
		}
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

var activeConfigPath string

func run(args []string) error {
	if len(args) == 0 {
		return withConfigPath(func(path string) error { return cmdApp(nil, path) })
	}

	switch args[0] {
	case "app", "serve":
		return withConfigPath(func(path string) error { return cmdApp(args[1:], path) })
	case "open":
		return withConfigPath(func(path string) error { return cmdOpen(args[1:], path) })
	case "status":
		return withConfigPath(func(path string) error { return cmdStatus(args[1:], path) })
	case "install":
		return withConfigPath(func(path string) error { return cmdInstall(args[1:], path) })
	case "uninstall":
		return withConfigPath(func(path string) error { return cmdUninstall(args[1:], path) })
	case "restart":
		return withConfigPath(func(path string) error { return cmdRestart(args[1:], path) })
	case "apply":
		return withConfigPath(func(path string) error { return cmdApply(args[1:], path) })
	case "history":
		return withConfigPath(func(path string) error { return cmdHistory(args[1:], path) })
	case "shell":
		return withConfigPath(func(path string) error { return cmdShell(args[1:], path) })
	case "graph":
		return withConfigPath(func(path string) error { return cmdGraph(args[1:], path) })
	case "compare":
		return withConfigPath(func(path string) error { return cmdCompare(args[1:], path) })
	case "changes":
		return withConfigPath(func(path string) error { return cmdChanges(args[1:], path) })
	case "stage":
		return withConfigPath(func(path string) error { return cmdStage(args[1:], path) })
	case "unstage":
		return withConfigPath(func(path string) error { return cmdUnstage(args[1:], path) })
	case "commit":
		return withConfigPath(func(path string) error { return cmdCommit(args[1:], path) })
	case "squash":
		return withConfigPath(func(path string) error { return cmdSquash(args[1:], path) })
	case "merge":
		return withConfigPath(func(path string) error { return cmdMerge(args[1:], path) })
	case "tag":
		return withConfigPath(func(path string) error { return cmdTag(args[1:], path) })
	case "combine":
		return withConfigPath(func(path string) error { return cmdCombine(args[1:], path) })
	case "fetch":
		return withConfigPath(func(path string) error { return cmdFetch(args[1:], path) })
	case "pull":
		return withConfigPath(func(path string) error { return cmdPull(args[1:], path) })
	case "push":
		return withConfigPath(func(path string) error { return cmdPush(args[1:], path) })
	case "version", "-version", "--version":
		fmt.Println(version.Full())
		return nil
	case "help", "-h", "--help":
		usage()
		return nil
	default:
		usage()
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func withConfigPath(run func(path string) error) error {
	path, err := app.ConfigPath()
	if err != nil {
		return err
	}
	activeConfigPath = path
	return run(path)
}

func usage() {
	fmt.Fprint(os.Stderr, `tachograph — the local history recorder for every worktree

Usage:
  tachograph [app] [--headless] [--no-open] [--debug] [--config PATH] [--port N] [--socket PATH]   start the desktop app
  tachograph open [--config PATH] [--port N]                                    open the running UI
  tachograph status [--config PATH] [--port N]                                  print the status report
  tachograph install [flags]                                                    register with Portier (requires portier)
  tachograph uninstall [flags]                                                  remove the Portier registration
  tachograph restart [flags]                                                    restart the Portier-managed instance
  tachograph apply [--config PATH] [--port N]                                   distribute copy rules from the root to its child worktrees
  tachograph shell [--config PATH] [--port N] [WORKTREE]                        open a shell in a child worktree
  tachograph graph [--limit N] [--json] [--config PATH] [--port N]              print the project commit graph (all refs)
  tachograph compare BASE [HEAD] [--file PATH] [--mode feature|both] [--json]   compare two refs in the current project
  tachograph changes [PATH] [--json]                                            list staged, unstaged and untracked files
  tachograph stage PATH... [--all]                                              stage files in the current worktree
  tachograph unstage PATH... [--all]                                            unstage files in the current worktree
  tachograph commit -m MESSAGE [--amend [--allow-published]] [--json]           commit or amend the staged changes
  tachograph merge SOURCE -m MESSAGE [--mode squash|merge|ff-only] [--into PATH] merge a source branch into the target
  tachograph tag NAME [REF] [-m MESSAGE] [--annotated] [--push] [--remote NAME]          create a tag, optionally push it
  tachograph tag push NAME [--remote NAME]                                             push an existing tag
  tachograph squash SOURCE -m MESSAGE [--into PATH] [--allow-unrelated]          squash a source branch into the target
  tachograph squash SOURCE --preview [--json]                                   show the commits a squash would combine
  tachograph squash --abort [--into PATH]                                       abort a pending squash
  tachograph combine HASH... -m MESSAGE [--allow-published] [--json]              combine tip commits into one
  tachograph combine HASH... --preview [--json]                                 show the combined commit plan
  tachograph fetch [--json]                                                     fetch every remote and prune stale refs
  tachograph pull [--json]                                                      fast-forward the current branch from its upstream
  tachograph push [--set-upstream] [--remote NAME] [--json]                     push (or publish) the current branch
  tachograph history init [--debug] [--data-dir DIR] [PATH]                       create/reuse a worktree's history store
  tachograph history snapshot [--debug] [--data-dir DIR] [PATH]                   snapshot a worktree
  tachograph version                                                            print the version

Run apply from the root worktree. It copies the global and repository-local rules
into every linked worktree of that project; from a linked worktree it exits with
the root path.

Run shell from the root worktree. It offers the linked worktrees of that project
and exits with the root path when started from a linked worktree. WORKTREE
matches a path (including a subdirectory), project/worktree, a directory name or
a branch; without it, an interactive picker opens. The shell exports
TACHOGRAPH_* markers and prints a short context block before it starts.

The app listens on 127.0.0.1 only. The default address is http://127.0.0.1:9211/.
--socket PATH listens on a Unix socket (Portier mode; implies --headless).
Portier commands are optional and require the portier CLI on PATH.
`)
}

func historyUsage() {
	fmt.Fprint(os.Stderr, `tachograph history — the recorder core

Usage:
  tachograph history init [--debug] [--data-dir DIR] [PATH]       create/reuse the history store for a worktree
  tachograph history snapshot [--debug] [--data-dir DIR] [PATH]    snapshot the worktree

PATH defaults to the current directory. The history root comes from history.root
in the config, unless --data-dir is set; otherwise it falls back to
$XDG_DATA_HOME/tachograph/history (or ~/.local/share/tachograph/history).
`)
}

func cmdInstall(args []string, defaultConfig string) error {
	flags := flag.NewFlagSet("install", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	configPath := flags.String("config", defaultConfig, "config file")
	name := flags.String("name", "tachograph", "portier registration name")
	mode := flags.String("mode", portier.DefaultMode, "lazy or eager")
	mise := flags.Bool("mise", false, "run through mise exec")
	miseTool := flags.String("mise-tool", "", "mise tool/executable name")
	miseDir := flags.String("mise-dir", "", "mise config directory")
	miseBin := flags.String("mise-bin", "", "mise binary")
	noOpen := flags.Bool("no-open", false, "do not open the URL after registration")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *mode != "lazy" && *mode != "eager" {
		return errors.New("mode must be lazy or eager")
	}
	cfg, err := app.LoadConfig(*configPath)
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
	if !*mise && portier.IsVersionedPath(exe) {
		fmt.Fprintln(os.Stderr, "warning: this binary lives in a versioned mise path; use --mise so updates follow")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	status, state, err := portier.Register(ctx, portier.RegisterConfig{
		Config:   *configPath,
		Name:     *name,
		Mode:     *mode,
		Exe:      exe,
		Mise:     *mise,
		MiseTool: *miseTool,
		MiseDir:  *miseDir,
		MiseBin:  *miseBin,
		Open:     !*noOpen,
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

func cmdUninstall(args []string, defaultConfig string) error {
	flags := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	configPath := flags.String("config", defaultConfig, "config file")
	name := flags.String("name", "", "portier registration name (default: stored or tachograph)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	registered := *name
	if state, err := portier.ReadState(*configPath); err == nil && registered == "" {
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
	if err := portier.RemoveState(*configPath); err != nil {
		return err
	}
	fmt.Printf("tachograph unregistered as %q\n", registered)
	return nil
}

func cmdRestart(args []string, defaultConfig string) error {
	flags := flag.NewFlagSet("restart", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	configPath := flags.String("config", defaultConfig, "config file")
	name := flags.String("name", "", "portier registration name (default: stored or tachograph)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	registered := *name
	if state, err := portier.ReadState(*configPath); err == nil && registered == "" {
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

func cmdApp(args []string, defaultConfig string) error {
	flags := flag.NewFlagSet("app", flag.ContinueOnError)
	configPath := flags.String("config", defaultConfig, "config file")
	headless := flags.Bool("headless", false, "run without a tray icon")
	noOpen := flags.Bool("no-open", false, "do not open the UI")
	socket := flags.String("socket", "", "listen on a Unix socket (Portier mode)")
	debug := flags.Bool("debug", false, "log writing git commands and verbose diagnostics")
	port := flags.Int("port", 0, "override the configured port")
	if err := flags.Parse(args); err != nil {
		return err
	}

	cfg, err := app.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	if *port != 0 {
		cfg.Server.Port = *port
	}

	level := slog.LevelInfo
	if *debug {
		level = slog.LevelDebug
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(logger)

	socketPath := strings.TrimSpace(*socket)
	if socketPath != "" {
		*headless = true
		*noOpen = true
	}
	instance, err := app.New(cfg, *configPath, app.Options{
		Headless: *headless,
		NoOpen:   *noOpen,
		Socket:   socketPath,
	}, logger)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return instance.Run(ctx)
}

func cmdOpen(args []string, defaultConfig string) error {
	cfg, configPath, err := loadConfigPath(args, defaultConfig)
	if err != nil {
		return err
	}
	base, _, err := serviceURL(configPath, cfg)
	if err != nil {
		return fmt.Errorf("portier status: %w", err)
	}
	return app.OpenUI(strings.TrimRight(base, "/") + "/")
}

func cmdStatus(args []string, defaultConfig string) error {
	cfg, configPath, err := loadConfigPath(args, defaultConfig)
	if err != nil {
		return err
	}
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

func loadConfigPath(args []string, defaultConfig string) (app.Config, string, error) {
	flags := flag.NewFlagSet("config", flag.ContinueOnError)
	configPath := flags.String("config", defaultConfig, "config file")
	port := flags.Int("port", 0, "override the configured port")
	if err := flags.Parse(args); err != nil {
		return app.Config{}, "", err
	}

	activeConfigPath = *configPath
	cfg, err := app.LoadConfig(*configPath)
	if err != nil {
		return app.Config{}, "", err
	}
	if *port != 0 {
		cfg.Server.Port = *port
	}
	return cfg, *configPath, nil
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

func cmdHistory(args []string, configPath string) error {
	if len(args) == 0 {
		historyUsage()
		return fmt.Errorf("history requires a subcommand")
	}

	subcommand := args[0]
	switch subcommand {
	case "init", "snapshot":
		return cmdHistoryCommand(subcommand, args[1:], configPath)
	case "help", "-h", "--help":
		historyUsage()
		return nil
	default:
		historyUsage()
		return fmt.Errorf("unknown history command %q", subcommand)
	}
}

func cmdHistoryCommand(subcommand string, args []string, configPath string) error {
	flags := flag.NewFlagSet("history "+subcommand, flag.ContinueOnError)
	dataDir := flags.String("data-dir", "", "history root (default: from config or XDG data directory)")
	debug := flags.Bool("debug", false, "log writing git commands")
	if err := flags.Parse(args); err != nil {
		return err
	}

	level := slog.LevelInfo
	if *debug {
		level = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})))

	path := flags.Arg(0)
	if path == "" {
		path = "."
	}

	root := *dataDir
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

func cmdApply(args []string, defaultConfig string) error {
	flags := flag.NewFlagSet("apply", flag.ContinueOnError)
	configPath := flags.String("config", defaultConfig, "config file")
	port := flags.Int("port", 0, "override the configured port")
	if err := flags.Parse(args); err != nil {
		return err
	}

	cfg, err := app.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	if *port != 0 {
		cfg.Server.Port = *port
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
	base, registration, err := serviceURL(*configPath, cfg)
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

func cmdShell(args []string, defaultConfig string) error {
	flags := flag.NewFlagSet("shell", flag.ContinueOnError)
	configPath := flags.String("config", defaultConfig, "config file")
	port := flags.Int("port", 0, "override the configured port")
	if err := flags.Parse(args); err != nil {
		return err
	}

	cfg, err := app.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	if *port != 0 {
		cfg.Server.Port = *port
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	base, registration, err := serviceURL(*configPath, cfg)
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

	query := strings.TrimSpace(strings.Join(flags.Args(), " "))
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
