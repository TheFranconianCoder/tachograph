package app

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"time"
)

// openExternalURL opens rawURL with the platform's default handler.
func openExternalURL(rawURL string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.CommandContext(ctx, "open", rawURL)
	case "windows":
		cmd = exec.CommandContext(ctx, "rundll32", "url.dll,FileProtocolHandler", rawURL)
	default:
		cmd = exec.CommandContext(ctx, "xdg-open", rawURL)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("open %s: %w", rawURL, err)
	}
	//nolint:errcheck // detached browser process has no meaningful exit status
	go func() { _ = cmd.Wait() }()

	return nil
}
