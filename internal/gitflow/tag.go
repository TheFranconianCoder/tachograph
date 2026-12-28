package gitflow

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ErrTagExists means the local tag already exists.
var ErrTagExists = errors.New("tag already exists")

// ErrInvalidTag means the tag name is not a valid Git tag ref.
var ErrInvalidTag = errors.New("invalid tag")

// ErrTagRejected means the remote refused the tag update, usually because a
// different tag with the same name already exists.
var ErrTagRejected = errors.New("tag push was rejected")

// TagOptions describes a new local tag and an optional follow-up push.
type TagOptions struct {
	Path      string
	Ref       string
	Name      string
	Message   string
	Annotated bool
	Push      bool
	Remote    string
}

// Tag creates a lightweight or annotated tag at Ref and optionally pushes it.
func (e *Engine) Tag(ctx context.Context, opts TagOptions) (Result, error) {
	dir, err := e.worktreeDir(ctx, opts.Path)
	if err != nil {
		return Result{}, err
	}
	name := strings.TrimSpace(opts.Name)
	if err := e.validateTagName(ctx, dir, name); err != nil {
		return Result{}, err
	}
	if e.tagExists(ctx, dir, name) {
		return Result{}, fmt.Errorf("%w: %s", ErrTagExists, name)
	}
	ref := strings.TrimSpace(opts.Ref)
	if ref == "" {
		ref = "HEAD"
	}
	var hash string
	if strings.EqualFold(ref, "HEAD") {
		hash, err = e.headCommit(ctx, dir)
	} else {
		hash, err = e.resolveRef(ctx, dir, ref)
	}
	if err != nil {
		return Result{}, err
	}
	message := strings.TrimSpace(opts.Message)
	if opts.Annotated && message == "" {
		return Result{}, ErrEmptyMessage
	}

	args := []string{"tag"}
	if opts.Annotated {
		args = append(args, "-a", "-m", message)
	} else {
		// tag.gpgSign=true would otherwise turn a plain `git tag` into an
		// annotated/signed tag and open an editor for TAG_EDITMSG.
		args = append(args, "--no-sign")
	}
	args = append(args, name, hash)
	output, err := e.run(ctx, dir, args...)
	if err != nil {
		return Result{}, fmt.Errorf("create tag: %w", err)
	}
	result := Result{
		State:  "succeeded",
		Output: joinOutput(fmt.Sprintf("tagged %s at %s", name, shortHash(hash)), output),
		Commit: hash,
	}
	if !opts.Push {
		return result, nil
	}

	pushed, err := e.PushTag(ctx, opts.Path, name, opts.Remote)
	result.Output = joinOutput(result.Output, pushed.Output)
	if err != nil {
		result.State = "failed"

		return result, err
	}

	return result, nil
}

// PushTag pushes one local tag without forcing and without pushing every tag.
func (e *Engine) PushTag(ctx context.Context, projectPath, name, remote string) (Result, error) {
	dir, err := e.worktreeDir(ctx, projectPath)
	if err != nil {
		return Result{}, err
	}
	name = strings.TrimSpace(name)
	if err := e.validateTagName(ctx, dir, name); err != nil {
		return Result{}, err
	}
	tagRef := "refs/tags/" + name
	if output, err := e.read(ctx, dir, "rev-parse", "--verify", "--quiet", tagRef+"^{commit}"); err != nil || strings.TrimSpace(output) == "" {
		return Result{}, fmt.Errorf("%w: %s", ErrUnknownRef, name)
	}
	remotes, err := e.remotes(ctx, dir)
	if err != nil {
		return Result{}, err
	}
	if len(remotes) == 0 {
		return Result{}, ErrNoRemotes
	}
	remote = strings.TrimSpace(remote)
	if remote == "" {
		switch {
		case containsString(remotes, "origin"):
			remote = "origin"
		case len(remotes) == 1:
			remote = remotes[0]
		}
	}
	if remote == "" || !validRemoteName(remote) || !containsString(remotes, remote) {
		return Result{}, fmt.Errorf("%w: %s", ErrUnknownRemote, remote)
	}

	output, err := e.runCombined(ctx, dir, "push", remote, tagRef)
	result := Result{Output: output}
	if err != nil {
		lower := strings.ToLower(output)
		switch {
		case isAuthFailure(lower):
			return result, fmt.Errorf("%w: run the same command in tachograph shell or a terminal", ErrAuthRequired)
		case isPushRejected(lower) || strings.Contains(lower, "already exists"):
			return result, fmt.Errorf("%w: %s", ErrTagRejected, strings.TrimSpace(output))
		default:
			return result, fmt.Errorf("push tag: %w", err)
		}
	}

	return Result{State: "succeeded", Output: joinOutput(fmt.Sprintf("pushed tag %s to %s", name, remote), output)}, nil
}

// DeleteTag removes a tag locally. When remote is set, the remote tag is
// deleted first so a failed remote request leaves the local tag in place.
func (e *Engine) DeleteTag(ctx context.Context, projectPath, name, remote string) (Result, error) {
	dir, err := e.worktreeDir(ctx, projectPath)
	if err != nil {
		return Result{}, err
	}
	name = strings.TrimSpace(name)
	if err := e.validateTagName(ctx, dir, name); err != nil {
		return Result{}, err
	}
	if !e.tagExists(ctx, dir, name) {
		return Result{}, fmt.Errorf("%w: %s", ErrUnknownRef, name)
	}

	tagRef := "refs/tags/" + name
	var output []string
	if strings.TrimSpace(remote) != "" {
		remotes, err := e.remotes(ctx, dir)
		if err != nil {
			return Result{}, err
		}
		if len(remotes) == 0 {
			return Result{}, ErrNoRemotes
		}
		remote = strings.TrimSpace(remote)
		if !validRemoteName(remote) || !containsString(remotes, remote) {
			return Result{}, fmt.Errorf("%w: %s", ErrUnknownRemote, remote)
		}
		pushed, pushErr := e.runCombined(ctx, dir, "push", remote, ":"+tagRef)
		lower := strings.ToLower(pushed)
		missing := strings.Contains(lower, "remote ref does not exist") ||
			strings.Contains(lower, "couldn't find remote ref")
		if pushErr != nil && !missing {
			result := Result{Output: pushed}
			if isAuthFailure(lower) {
				return result, fmt.Errorf("%w: run the same command in tachograph shell or a terminal", ErrAuthRequired)
			}

			return result, fmt.Errorf("delete remote tag: %w", pushErr)
		}
		output = append(output, pushed)
		if missing {
			output = append(output, fmt.Sprintf("tag %s is not on %s", name, remote))
		} else {
			output = append(output, fmt.Sprintf("deleted tag %s on %s", name, remote))
		}
	}

	local, err := e.run(ctx, dir, "tag", "-d", name)
	output = append(output, local)
	if err != nil {
		return Result{Output: joinOutput(output...)}, fmt.Errorf("delete tag: %w", err)
	}
	output = append(output, fmt.Sprintf("deleted tag %s", name))

	return Result{State: "succeeded", Output: joinOutput(output...)}, nil
}

func (e *Engine) validateTagName(ctx context.Context, dir, name string) error {
	if err := validateRefName(name); err != nil {
		return fmt.Errorf("%w: %s", ErrInvalidTag, name)
	}
	if _, code, err := e.runStatus(ctx, dir, "check-ref-format", "refs/tags/"+name); err != nil || code != 0 {
		return fmt.Errorf("%w: %s", ErrInvalidTag, name)
	}

	return nil
}

func (e *Engine) tagExists(ctx context.Context, dir, name string) bool {
	output, err := e.read(ctx, dir, "rev-parse", "--verify", "--quiet", "refs/tags/"+name)

	return err == nil && strings.TrimSpace(output) != ""
}
