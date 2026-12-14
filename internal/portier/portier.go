// Package portier is Tachograph's optional bridge to the Portier agent. It only
// runs when the user asks for it; the normal app never imports this package.
package portier

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	stateName   = "portier.json"
	DefaultMode = "eager" // Tachograph is a recorder: eager by default.
)

// State is the pointer from this config directory to its Portier registration.
type State struct {
	Name         string    `json:"name"`
	Origin       string    `json:"origin"`
	RegisteredAt time.Time `json:"registered_at"`
}

// AppStatus mirrors the subset of portier's AppStatus this app prints.
type AppStatus struct {
	Name       string `json:"name"`
	Origin     string `json:"origin"`
	Mode       string `json:"mode"`
	State      string `json:"state"`
	Runner     string `json:"runner"`
	MiseTool   string `json:"mise_tool"`
	MiseDir    string `json:"mise_dir"`
	LastError  string `json:"last_error"`
	AppVersion string `json:"app_version"`
}

// RegisterConfig describes the registration request.
type RegisterConfig struct {
	Config   string
	Name     string
	Mode     string
	Exe      string
	Mise     bool
	MiseTool string
	MiseDir  string
	MiseBin  string
	Open     bool
}

// StatePath returns the registration pointer next to the config file.
func StatePath(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), stateName)
}

// Find locates the portier CLI.
func Find() (string, error) {
	path, err := exec.LookPath("portier")
	if err != nil {
		return "", errors.New("portier is required for this command: install it from a release or with `go install github.com/TheFranconianCoder/portier/cmd/portier@latest`")
	}
	return path, nil
}

// ReadState reads the pointer. A missing file is os.ErrNotExist.
func ReadState(configPath string) (State, error) {
	raw, err := os.ReadFile(StatePath(configPath))
	if err != nil {
		return State{}, err
	}
	var state State
	if err := json.Unmarshal(raw, &state); err != nil {
		return State{}, fmt.Errorf("parse %s: %w", StatePath(configPath), err)
	}
	if state.Name == "" {
		return State{}, fmt.Errorf("%s has no registration name", StatePath(configPath))
	}
	return state, nil
}

// WriteState stores the pointer atomically.
func WriteState(configPath string, state State) error {
	path := StatePath(configPath)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "portier-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}()
	if err := tmp.Chmod(0o600); err != nil {
		return err
	}
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// RemoveState removes the pointer; a missing file is fine.
func RemoveState(configPath string) error {
	err := os.Remove(StatePath(configPath))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Register registers this Tachograph installation and stores the pointer.
func Register(ctx context.Context, cfg RegisterConfig) (AppStatus, State, error) {
	if strings.TrimSpace(cfg.Config) == "" {
		return AppStatus{}, State{}, errors.New("config path is empty")
	}
	bin, err := Find()
	if err != nil {
		return AppStatus{}, State{}, err
	}
	name := registrationName(cfg.Name)
	args, err := registerArgs(cfg)
	if err != nil {
		return AppStatus{}, State{}, err
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		// The daemon keeps the registration when the app fails to become
		// ready, so keep the pointer too. `status`, `open` and the browser can
		// then show the real error instead of the stale standalone URL.
		if failed, statusErr := Status(ctx, name); statusErr == nil && failed.Origin != "" {
			state := State{Name: failed.Name, Origin: failed.Origin, RegisteredAt: time.Now().UTC()}
			_ = WriteState(cfg.Config, state)
			if failed.LastError != "" {
				return AppStatus{}, state, fmt.Errorf("portier register: %s", failed.LastError)
			}
			return AppStatus{}, state, fmt.Errorf("portier register: %w", err)
		}
		return AppStatus{}, State{}, fmt.Errorf("portier register: %w", err)
	}
	var status AppStatus
	if err := json.Unmarshal(stdout.Bytes(), &status); err != nil {
		return AppStatus{}, State{}, fmt.Errorf("parse portier response: %w", err)
	}
	if status.Name == "" {
		return AppStatus{}, State{}, errors.New("portier returned no app name")
	}
	state := State{Name: status.Name, Origin: status.Origin, RegisteredAt: time.Now().UTC()}
	if err := WriteState(cfg.Config, state); err != nil {
		return AppStatus{}, State{}, err
	}
	return status, state, nil
}

// registrationName is the identity Portier uses for this app. The name, not the
// binary path, survives updates.
func registrationName(value string) string {
	if name := strings.TrimSpace(value); name != "" {
		return name
	}
	return "tachograph"
}

func registerArgs(cfg RegisterConfig) ([]string, error) {
	configPath, err := filepath.Abs(cfg.Config)
	if err != nil {
		return nil, err
	}
	name := registrationName(cfg.Name)
	mode := strings.TrimSpace(cfg.Mode)
	if mode == "" {
		mode = DefaultMode
	}
	args := []string{
		"register",
		"--name", name,
		"--arg=app",
		"--arg=--config",
		"--arg=" + configPath,
		"--mode", mode,
		"--health", "/api/v1/health",
		"--quit", "/api/v1/quit",
		"--json",
	}
	if cfg.Mise {
		tool := strings.TrimSpace(cfg.MiseTool)
		if tool == "" {
			tool = name
		}
		args = append(args, "--mise", "--mise-tool", tool)
		if dir := strings.TrimSpace(cfg.MiseDir); dir != "" {
			args = append(args, "--mise-dir", dir)
		}
		if bin := strings.TrimSpace(cfg.MiseBin); bin != "" {
			args = append(args, "--mise-bin", bin)
		}
	} else {
		exe := strings.TrimSpace(cfg.Exe)
		if exe == "" {
			return nil, errors.New("executable path is empty")
		}
		abs, err := filepath.Abs(exe)
		if err != nil {
			return nil, err
		}
		args = append(args, "--command", abs)
	}
	if !cfg.Open {
		args = append(args, "--open=false")
	}
	return args, nil
}

// Status reads a registration through the portier CLI.
func Status(ctx context.Context, name string) (AppStatus, error) {
	bin, err := Find()
	if err != nil {
		return AppStatus{}, err
	}
	cmd := exec.CommandContext(ctx, bin, "status", name, "--json")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return AppStatus{}, errors.New(msg)
	}
	var status AppStatus
	if err := json.Unmarshal(stdout.Bytes(), &status); err != nil {
		return AppStatus{}, fmt.Errorf("parse portier status: %w", err)
	}
	return status, nil
}

// Unregister removes the registration.
func Unregister(ctx context.Context, name string) error {
	bin, err := Find()
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, bin, "unregister", name)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// Restart asks portier to restart the managed app.
func Restart(ctx context.Context, name string) error {
	bin, err := Find()
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, bin, "restart-app", name)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// IsVersionedPath reports whether path points into a mise install directory.
func IsVersionedPath(path string) bool {
	slashed := filepath.ToSlash(path)
	return strings.Contains(slashed, "/mise/installs/") || strings.Contains(slashed, "/.local/share/mise/installs/")
}
