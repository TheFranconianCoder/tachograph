package gitflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestGitHelperIgnoresHostileConfig guards the test isolation itself. On a
// machine with tag.gpgSign=true and an editor that cannot open a terminal, the
// fixture's `git tag` used to stop the whole run (the pre-push hook waits
// forever). Git must see neither the global configuration nor the editor.
func TestGitHelperIgnoresHostileConfig(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "init", "-b", "main")
	git(t, repo, "config", "user.name", "Test")
	git(t, repo, "config", "user.email", "test@example.com")
	write(t, filepath.Join(repo, "base.txt"), "base\n")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-m", "base")

	dir := t.TempDir()
	config := filepath.Join(dir, "gitconfig")
	if err := os.WriteFile(config, []byte("[tag]\n\tgpgSign = true\n[commit]\n\tgpgSign = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, "editor-ran")
	editor := filepath.Join(dir, "editor.sh")
	if err := os.WriteFile(editor, []byte("#!/bin/sh\ntouch "+marker+"\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Simulate the developer's machine. The helper appends its own isolation
	// after os.Environ(), so these values must lose.
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	t.Setenv("GIT_EDITOR", editor)
	t.Setenv("GIT_SEQUENCE_EDITOR", editor)

	git(t, repo, "tag", "v9.9.9")

	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the hostile editor ran; the test environment is not isolated")
	}
	if got := strings.TrimSpace(git(t, repo, "cat-file", "-t", "v9.9.9")); got != "commit" {
		t.Fatalf("tag object type = %q, want commit (lightweight)", got)
	}
}
