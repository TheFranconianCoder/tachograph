//go:build linux

package desktop

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/term"

	"github.com/TheFranconianCoder/tachograph/internal/paths"
)

const detachedEnv = "TACHOGRAPH_DETACHED"

// DetachFromTerminal relaunches the tray supervisor in its own session when
// Tachograph is started from an interactive terminal, so the shell prompt
// returns immediately. It reports whether the parent process should exit.
func DetachFromTerminal(foreground bool) bool {
	if foreground || os.Getenv(detachedEnv) == "1" {
		return false
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) && !term.IsTerminal(int(os.Stdout.Fd())) {
		return false
	}
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	logPath := paths.LogFile()
	if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err != nil {
		fmt.Fprintf(os.Stderr, "tachograph: create log directory: %v\n", err)

		return false
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tachograph: open log %s: %v\n", logPath, err)

		return false
	}
	cmd := exec.CommandContext(context.Background(), exe, os.Args[1:]...)
	cmd.Env = append(os.Environ(), detachedEnv+"=1")
	cmd.Stdin = nil
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		//nolint:errcheck // best-effort close
		_ = logFile.Close()
		fmt.Fprintf(os.Stderr, "tachograph: start background tray: %v\n", err)

		return false
	}
	//nolint:errcheck // best-effort close
	_ = logFile.Close()
	//nolint:errcheck // passing ownership of the detached process
	_ = cmd.Process.Release()
	fmt.Printf("Tachograph started in the background. Logs: %s\n", logPath)

	return true
}
