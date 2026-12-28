package gitflow

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestAmendMessageAndStagedTree(t *testing.T) {
	repo := mergeRepo(t)
	ctx := t.Context()
	engine := NewEngine(Options{})
	before := strings.TrimSpace(git(t, repo, "rev-parse", "HEAD"))

	write(t, filepath.Join(repo, "staged.txt"), "staged\n")
	git(t, repo, "add", "staged.txt")
	result, err := engine.Amend(ctx, AmendOptions{Path: repo, Message: "base amended"})
	if err != nil {
		t.Fatalf("Amend: %v", err)
	}
	if result.Commit == "" || result.Commit == before {
		t.Errorf("commit = %q, want a rewritten hash", result.Commit)
	}
	if subject := strings.TrimSpace(git(t, repo, "log", "-1", "--format=%s")); subject != "base amended" {
		t.Errorf("subject = %q", subject)
	}
	if files := strings.TrimSpace(git(t, repo, "show", "--format=", "--name-only", "HEAD")); !strings.Contains(files, "staged.txt") {
		t.Errorf("amended tree files = %q", files)
	}
}

func TestAmendRejectsNoOpAndPublishedHistory(t *testing.T) {
	repo := mergeRepo(t)
	ctx := t.Context()
	engine := NewEngine(Options{})
	message := strings.TrimSpace(git(t, repo, "log", "-1", "--format=%B"))
	if _, err := engine.Amend(ctx, AmendOptions{Path: repo, Message: message}); !errors.Is(err, ErrNothingToAmend) {
		t.Errorf("no-op amend error = %v, want ErrNothingToAmend", err)
	}

	fx := newFixture(t)
	git(t, fx.main, "push", "origin", "main")
	preview, err := fx.engine.AmendPreview(ctx, fx.main)
	if err != nil {
		t.Fatalf("AmendPreview: %v", err)
	}
	if !preview.Published {
		t.Fatalf("preview = %+v, want published", preview)
	}
	if _, err := fx.engine.Amend(ctx, AmendOptions{Path: fx.main, Message: "rewritten"}); !errors.Is(err, ErrPublishedHistory) {
		t.Errorf("published amend error = %v, want ErrPublishedHistory", err)
	}
	if _, err := fx.engine.Amend(ctx, AmendOptions{
		Path:           fx.main,
		Message:        "rewritten",
		AllowPublished: true,
	}); err != nil {
		t.Errorf("published amend with opt-in: %v", err)
	}
}

func TestAmendRejectsStaleTip(t *testing.T) {
	repo := mergeRepo(t)
	ctx := t.Context()
	engine := NewEngine(Options{})
	stale := strings.TrimSpace(git(t, repo, "rev-parse", "HEAD"))

	write(t, filepath.Join(repo, "next.txt"), "next\n")
	git(t, repo, "add", "next.txt")
	git(t, repo, "commit", "-m", "next")

	if _, err := engine.Amend(ctx, AmendOptions{
		Path:         repo,
		Message:      "rewritten",
		ExpectedHead: stale,
	}); !errors.Is(err, ErrTipChanged) {
		t.Errorf("stale amend error = %v, want ErrTipChanged", err)
	}
	if subject := strings.TrimSpace(git(t, repo, "log", "-1", "--format=%s")); subject != "next" {
		t.Errorf("subject = %q, the stale rewrite must not touch the new tip", subject)
	}
}

func TestAmendSignsUnsignedCommit(t *testing.T) {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen is required for the signature fixture")
	}
	repo := mergeRepo(t)
	ctx := t.Context()
	engine := NewEngine(Options{})

	key := filepath.Join(t.TempDir(), "signing-key")
	command := exec.CommandContext(t.Context(), "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, output)
	}
	publicKey, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	allowed := filepath.Join(filepath.Dir(key), "allowed_signers")
	if err := os.WriteFile(allowed, []byte("test@example.com "+strings.TrimSpace(string(publicKey))+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "config", "gpg.format", "ssh")
	git(t, repo, "config", "user.signingkey", key+".pub")
	git(t, repo, "config", "gpg.ssh.allowedSignersFile", allowed)
	git(t, repo, "config", "commit.gpgsign", "false")

	preview, err := engine.AmendPreview(ctx, repo)
	if err != nil {
		t.Fatalf("AmendPreview: %v", err)
	}
	if preview.Signed {
		t.Fatal("fixture commit is unexpectedly signed")
	}
	if !preview.SigningConfigured {
		t.Errorf("preview = %+v, want signingConfigured", preview)
	}

	result, err := engine.Amend(ctx, AmendOptions{
		Path:    repo,
		Message: preview.Message,
		Sign:    true,
	})
	if err != nil {
		t.Fatalf("Amend with sign: %v", err)
	}
	if result.Commit == "" || result.Commit == preview.Head {
		t.Errorf("commit = %q, want a rewritten hash", result.Commit)
	}
	if signature := strings.TrimSpace(git(t, repo, "log", "-1", "--format=%G?")); signature != "G" {
		t.Errorf("signature = %q, want G", signature)
	}
	rewritten, err := engine.AmendPreview(ctx, repo)
	if err != nil {
		t.Fatalf("AmendPreview(rewritten): %v", err)
	}
	if !rewritten.Signed {
		t.Errorf("preview = %+v, want a signed commit", rewritten)
	}
}
