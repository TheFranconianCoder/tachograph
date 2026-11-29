package gitflow

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ErrNothingToAmend means the staged tree and the message are unchanged.
var ErrNothingToAmend = errors.New("nothing to amend")

// AmendPreview describes the current tip and its publish state before an amend.
type AmendPreview struct {
	Path              string `json:"path"`
	Branch            string `json:"branch"`
	Head              string `json:"head"`
	Parent            string `json:"parent,omitempty"`
	Subject           string `json:"subject"`
	Message           string `json:"message"`
	Staged            int    `json:"staged"`
	Unstaged          int    `json:"unstaged"`
	Published         bool   `json:"published"`
	Signed            bool   `json:"signed"`
	SigningConfigured bool   `json:"signingConfigured"`
}

// AmendOptions describes a history rewrite of the current tip.
type AmendOptions struct {
	Path           string
	Message        string
	AllowPublished bool
	// Sign forces -S even when commit.gpgSign is false, so an unsigned commit
	// can be rewritten with a signature.
	Sign bool
	// ExpectedHead refuses the rewrite when the branch moved since the caller
	// selected the commit.
	ExpectedHead string
}

// AmendPreview reads the tip, its message and the staged set.
func (e *Engine) AmendPreview(ctx context.Context, worktreePath string) (AmendPreview, error) {
	dir, err := e.worktreeDir(ctx, worktreePath)
	if err != nil {
		return AmendPreview{}, err
	}
	if err := e.ensureMutable(ctx, dir); err != nil {
		return AmendPreview{}, err
	}
	branch, err := e.currentBranch(ctx, dir)
	if err != nil {
		return AmendPreview{}, err
	}
	head, err := e.headCommit(ctx, dir)
	if err != nil {
		return AmendPreview{}, err
	}
	message, err := e.commitMessage(ctx, dir, head)
	if err != nil {
		return AmendPreview{}, err
	}
	subject, err := e.read(ctx, dir, "show", "-s", "--format=%s", head)
	if err != nil {
		return AmendPreview{}, fmt.Errorf("read commit subject: %w", err)
	}
	changes, err := e.Changes(ctx, dir)
	if err != nil {
		return AmendPreview{}, err
	}
	staged := 0
	unstaged := 0
	for _, change := range changes {
		if change.Staged {
			staged++
		}
		if change.Unstaged && !change.Untracked {
			unstaged++
		}
	}
	published, err := e.publishedSelection(ctx, dir, []string{head})
	if err != nil {
		return AmendPreview{}, err
	}
	signature := ""
	signed := false
	if status, statusErr := e.read(ctx, dir, "show", "-s", "--format=%G?", head); statusErr == nil {
		signature = strings.TrimSpace(status)
		signed = signature != "" && signature != "N"
	}
	if !signed {
		signed = e.detectSignedCommits(ctx, dir, []string{head})[head]
	}
	preview := AmendPreview{
		Path:              dir,
		Branch:            branch,
		Head:              head,
		Subject:           strings.TrimSpace(subject),
		Message:           message,
		Staged:            staged,
		Unstaged:          unstaged,
		Published:         published,
		Signed:            signed,
		SigningConfigured: e.signingConfigured(ctx, dir),
	}
	if parent, parentErr := e.commitParents(ctx, dir, head); parentErr == nil && len(parent) > 0 {
		preview.Parent = parent[0]
	}
	return preview, nil
}

// Amend rewrites the current tip with a new message and the staged tree.
func (e *Engine) Amend(ctx context.Context, opts AmendOptions) (Result, error) {
	message := strings.TrimSpace(opts.Message)
	if message == "" {
		return Result{}, ErrEmptyMessage
	}
	preview, err := e.AmendPreview(ctx, opts.Path)
	if err != nil {
		return Result{}, err
	}
	if opts.ExpectedHead != "" && preview.Head != opts.ExpectedHead {
		return Result{}, ErrTipChanged
	}
	if preview.Published && !opts.AllowPublished {
		return Result{}, ErrPublishedHistory
	}
	signing := opts.Sign && !preview.Signed
	if preview.Staged == 0 && strings.TrimSpace(preview.Message) == message && !signing {
		return Result{}, ErrNothingToAmend
	}
	args := []string{"commit", "--amend", "-m", message}
	if signing {
		args = append(args, "-S")
	}
	output, err := e.run(ctx, preview.Path, args...)
	if err != nil {
		return Result{}, fmt.Errorf("amend commit: %w", err)
	}
	head, err := e.headCommit(ctx, preview.Path)
	if err != nil {
		return Result{}, err
	}
	return Result{State: "succeeded", Output: output, Commit: head}, nil
}

// signingConfigured reports whether Git has a key or commit.gpgSign enabled.
// A forced -S can still fail when the key is unusable, but this avoids
// defaulting the sign option on in repositories that never sign.
func (e *Engine) signingConfigured(ctx context.Context, dir string) bool {
	if key, err := e.read(ctx, dir, "config", "--get", "user.signingkey"); err == nil && strings.TrimSpace(key) != "" {
		return true
	}
	if value, err := e.read(ctx, dir, "config", "--bool", "--get", "commit.gpgSign"); err == nil && strings.TrimSpace(value) == "true" {
		return true
	}
	return false
}
