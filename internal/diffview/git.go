package diffview

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// baseEnv keeps Git deterministic and non-interactive: no localized text and no
// hidden credential prompt.
func baseEnv() []string {
	return []string{"LC_ALL=C", "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0"}
}

// runGit runs git in dir and returns trimmed stdout. A non-zero exit is an
// error carrying git's stderr.
func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	stdout, stderr, err := runGitRaw(ctx, dir, nil, args...)
	if err != nil {
		message := strings.TrimSpace(stderr)
		if message == "" {
			message = strings.TrimSpace(stdout)
		}

		return strings.TrimSpace(stdout), fmt.Errorf("git %s: %w (%s)", strings.Join(args, " "), err, message)
	}

	return strings.TrimSpace(stdout), nil
}

// runGitEnv is runGit with extra environment variables, used for difftastic.
func runGitEnv(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	stdout, stderr, err := runGitRaw(ctx, dir, env, args...)
	if err != nil {
		message := strings.TrimSpace(stderr)
		if message == "" {
			message = strings.TrimSpace(stdout)
		}

		return strings.TrimSpace(stdout), fmt.Errorf("git %s: %w (%s)", strings.Join(args, " "), err, message)
	}

	return strings.TrimSpace(stdout), nil
}

func runGitRaw(ctx context.Context, dir string, env []string, args ...string) (string, string, error) {
	command := exec.CommandContext(ctx, "git", append([]string{"-c", "log.showSignature=false", "-C", dir}, args...)...)
	command.Env = append(append(os.Environ(), baseEnv()...), env...)
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	err := command.Run()
	if err != nil {
		// `git diff --no-index` exits 1 when the files differ. That is the
		// normal case for an untracked preview, not a failure.
		exit := &exec.ExitError{}
		if errors.As(err, &exit) {
			return stdout.String(), stderr.String(), nil
		}
	}

	return stdout.String(), stderr.String(), err
}
