package gitflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitHooksRunInWorktreeDirectory(t *testing.T) {
	fx := newFixture(t)
	commonDir := strings.TrimSpace(git(t, fx.main, "rev-parse", "--path-format=absolute", "--git-common-dir"))
	hooks := filepath.Join(commonDir, "hooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	hook := filepath.Join(hooks, "pre-commit")
	script := `#!/bin/sh
set -eu
printf '%s\n%s\n' "$PWD" "$(pwd)" > "$TACHOGRAPH_HOOK_OUT"
cat .mise.toml >/dev/null
`
	if err := os.WriteFile(hook, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(hook) })

	for _, testCase := range []struct {
		name string
		dir  string
	}{
		{name: "main worktree", dir: fx.main},
		{name: "linked worktree", dir: fx.feature},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "hook-cwd.txt")
			t.Setenv("TACHOGRAPH_HOOK_OUT", out)
			write(t, filepath.Join(testCase.dir, ".mise.toml"), "[env]\nHOOK_MISE_TEST = \"present\"\n")
			name := "hook-cwd.txt"
			write(t, filepath.Join(testCase.dir, name), testCase.name+"\n")
			git(t, testCase.dir, "add", name)

			if _, err := fx.engine.Commit(t.Context(), testCase.dir, "hook cwd "+testCase.name); err != nil {
				t.Fatalf("Commit: %v", err)
			}
			data, err := os.ReadFile(out)
			if err != nil {
				t.Fatalf("read hook output: %v", err)
			}
			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			if len(lines) != 2 || lines[0] != testCase.dir || lines[1] != testCase.dir {
				t.Errorf("hook directories = %q, want PWD and cwd %q", lines, testCase.dir)
			}
		})
	}
}
