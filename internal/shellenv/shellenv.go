// Package shellenv resolves the environment of the user's login shell.
//
// A desktop app started from a launcher or from systemd inherits a PATH that lacks the
// entries the user's shell adds (mise shims, ~/.local/bin). That is invisible until a
// child process resolves another tool by name: Git runs the lefthook hooks, which run
// `task`, which runs `go` and `pnpm`. The same commit that works in a terminal then
// fails with "task: not found".
//
// The app therefore asks the login shell once at startup and applies its PATH to its
// own process, so every child inherits the environment a terminal would have.
package shellenv

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// resolveTimeout bounds the login shell. An interactive rc file that waits for input
// or a slow prompt must slow the start down, never hang it.
const resolveTimeout = 4 * time.Second

// Resolve returns the PATH of the user's login shell. optOutVar names the environment
// variable that disables the lookup when it is set to 0, false, no or off.
//
// ok is false when the lookup is disabled, unsupported (Windows has no login shell) or
// failed; the caller then keeps the inherited PATH.
func Resolve(optOutVar string) (string, bool) {
	return resolve(optOutVar, resolveTimeout)
}

func resolve(optOutVar string, timeout time.Duration) (string, bool) {
	if runtime.GOOS == "windows" || disabled(os.Getenv(optOutVar)) {
		return "", false
	}

	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	// -i reads the interactive rc files (where PATH is usually extended) and -l the
	// login files, exactly like a fresh terminal. `env` prints the resulting
	// environment and works in bash, zsh and fish alike, unlike `echo $PATH`.
	cmd := exec.CommandContext(ctx, shell, "-ilc", "env")
	// A login shell may start children (a plugin manager, an agent) that inherit stdout;
	// after the context expires, close the pipes instead of waiting for those children.
	cmd.WaitDelay = 500 * time.Millisecond
	var out bytes.Buffer
	cmd.Stdout = &out

	// A broken rc file can make the shell exit non-zero while still exporting a usable
	// environment, so the output is judged on its own. A timeout is a failure.
	_ = cmd.Run() //nolint:errcheck // the exit status is not the signal here; the output and ctx are
	if ctx.Err() != nil {
		return "", false
	}

	path := lastPath(out.String())
	if path == "" {
		return "", false
	}

	return path, true
}

// lastPath returns the last PATH value in an environment dump. Banner lines and prompt
// noise are ignored, and a shell that prints an earlier PATH before sourcing its rc
// files cannot win.
func lastPath(out string) string {
	lines := strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		value, ok := strings.CutPrefix(strings.TrimRight(lines[i], "\r"), "PATH=")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		if value == "" || !strings.Contains(value, "/") {
			continue
		}

		return value
	}

	return ""
}

func disabled(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "0", "false", "no", "off":
		return true
	}

	return false
}
