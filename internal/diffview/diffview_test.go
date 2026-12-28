package diffview

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheFranconianCoder/tachograph/internal/testutil"
)

func TestRenderModes(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	mustGit(t, repo, "init", "-b", "main")
	mustGit(t, repo, "config", "user.name", "Test")
	mustGit(t, repo, "config", "user.email", "test@example.com")
	writeFile(t, filepath.Join(repo, "a.txt"), "one\n")
	mustGit(t, repo, "add", "-A")
	mustGit(t, repo, "commit", "-m", "base")

	renderer := Renderer{}
	writeFile(t, filepath.Join(repo, "a.txt"), "two\n")

	worktree, err := renderer.Render(t.Context(), Request{Dir: repo, Worktree: true})
	if err != nil {
		t.Fatalf("worktree render: %v", err)
	}
	if !strings.Contains(worktree.Patch, "+two") || worktree.Tool != "git" {
		t.Errorf("worktree patch = %q (%s)", worktree.Patch, worktree.Tool)
	}

	mustGit(t, repo, "add", "-A")
	staged, err := renderer.Render(t.Context(), Request{Dir: repo, Staged: true})
	if err != nil {
		t.Fatalf("staged render: %v", err)
	}
	if !strings.Contains(staged.Patch, "+two") {
		t.Errorf("staged patch = %q", staged.Patch)
	}

	writeFile(t, filepath.Join(repo, "new.txt"), "new\n")
	untracked, err := renderer.Render(t.Context(), Request{Dir: repo, Untracked: "new.txt"})
	if err != nil {
		t.Fatalf("untracked render: %v", err)
	}
	if !strings.Contains(untracked.Patch, "+new") {
		t.Errorf("untracked patch = %q", untracked.Patch)
	}

	if _, err := renderer.Render(t.Context(), Request{Dir: repo}); err == nil {
		t.Error("render without a mode succeeded")
	}
	if _, err := renderer.Render(t.Context(), Request{Dir: repo, Staged: true, Worktree: true}); err == nil {
		t.Error("render with two modes succeeded")
	}
}

func TestBound(t *testing.T) {
	short := "a\nb\n"
	if bounded, truncated := Bound(short); bounded != short || truncated {
		t.Errorf("Bound(short) = %q, %v", bounded, truncated)
	}

	long := strings.Repeat("x\n", MaxPatchBytes)
	bounded, truncated := Bound(long)
	if !truncated {
		t.Error("long patch was not truncated")
	}
	if len(bounded) > MaxPatchBytes || !strings.HasSuffix(bounded, "x") {
		t.Errorf("bounded length = %d, suffix = %q", len(bounded), bounded[len(bounded)-2:])
	}
}

func mustGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	command := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir}, args...)...)
	command.Env = append(os.Environ(), testutil.GitEnv()...)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
