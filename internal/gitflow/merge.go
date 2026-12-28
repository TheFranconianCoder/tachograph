package gitflow

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// Merge modes for a source branch.
const (
	MergeModeSquash      = "squash"
	MergeModeCommit      = "merge"
	MergeModeFastForward = "ff-only"
)

// ErrMergeConflicts means a regular merge stopped with unmerged paths.
var ErrMergeConflicts = errors.New("merge stopped with conflicts")

// ErrNotFastForward means the target cannot fast-forward to the source.
var ErrNotFastForward = errors.New("target cannot fast-forward to the source")

// ErrAlreadyUpToDate means the target already contains every source commit.
var ErrAlreadyUpToDate = errors.New("target is already up to date")

// ErrInvalidMergeMode means the requested merge mode is unknown.
var ErrInvalidMergeMode = errors.New("unknown merge mode")

// MergeConflictError reports unmerged paths after a regular merge. It matches
// ErrMergeConflicts and ErrConflicts, and leaves MERGE_HEAD in place for
// AbortMerge.
type MergeConflictError struct {
	Paths []string
}

func (e *MergeConflictError) Error() string {
	if len(e.Paths) == 0 {
		return ErrMergeConflicts.Error()
	}

	return fmt.Sprintf("%s: %s", ErrMergeConflicts, strings.Join(e.Paths, ", "))
}

func (e *MergeConflictError) Is(target error) bool {
	return target == ErrMergeConflicts || target == ErrConflicts
}

// MergeOptions describes a branch merge into a target worktree.
type MergeOptions struct {
	Target         string
	Source         string
	Mode           string
	Message        string
	AllowUnrelated bool
}

// Merge merges a source branch into the target with squash, a real merge
// commit or a fast-forward. It never resolves conflicts.
func (e *Engine) Merge(ctx context.Context, opts MergeOptions) (Result, error) {
	mode := strings.ToLower(strings.TrimSpace(opts.Mode))
	if mode == "" {
		mode = MergeModeSquash
	}
	switch mode {
	case MergeModeSquash:
		return e.Squash(ctx, SquashOptions{
			Target:         opts.Target,
			Source:         opts.Source,
			Message:        opts.Message,
			AllowUnrelated: opts.AllowUnrelated,
		})
	case MergeModeCommit:
		return e.mergeCommit(ctx, opts)
	case MergeModeFastForward:
		return e.fastForward(ctx, opts)
	default:
		return Result{}, fmt.Errorf("%w: %s", ErrInvalidMergeMode, mode)
	}
}

func (e *Engine) fastForward(ctx context.Context, opts MergeOptions) (Result, error) {
	dir, targetHead, sourceHash, err := e.mergeTargets(ctx, opts)
	if err != nil {
		return Result{}, err
	}
	if err := e.ensureMutable(ctx, dir); err != nil {
		return Result{}, err
	}
	clean, err := e.targetClean(ctx, dir)
	if err != nil {
		return Result{}, err
	}
	if !clean {
		return Result{}, ErrTargetDirty
	}
	if targetHead == sourceHash {
		return Result{}, ErrAlreadyUpToDate
	}
	base, err := e.mergeBase(ctx, dir, targetHead, sourceHash)
	if err != nil {
		return Result{}, err
	}
	if base == "" && !opts.AllowUnrelated {
		return Result{}, ErrUnrelated
	}
	if !e.isAncestor(ctx, dir, targetHead, sourceHash) {
		return Result{}, ErrNotFastForward
	}
	output, err := e.run(ctx, dir, "merge", "--ff-only", sourceHash)
	if err != nil {
		return Result{}, fmt.Errorf("fast-forward merge: %w", err)
	}
	head, err := e.headCommit(ctx, dir)
	if err != nil {
		return Result{}, err
	}

	return Result{State: "fast-forward", Output: output, Commit: head}, nil
}

func (e *Engine) mergeCommit(ctx context.Context, opts MergeOptions) (Result, error) {
	message := strings.TrimSpace(opts.Message)
	if message == "" {
		return Result{}, ErrEmptyMessage
	}
	dir, targetHead, sourceHash, err := e.mergeTargets(ctx, opts)
	if err != nil {
		return Result{}, err
	}
	if err := e.ensureMutable(ctx, dir); err != nil {
		return Result{}, err
	}
	clean, err := e.targetClean(ctx, dir)
	if err != nil {
		return Result{}, err
	}
	if !clean {
		return Result{}, ErrTargetDirty
	}
	if targetHead == sourceHash {
		return Result{}, ErrAlreadyUpToDate
	}
	base, err := e.mergeBase(ctx, dir, targetHead, sourceHash)
	if err != nil {
		return Result{}, err
	}
	if base == "" && !opts.AllowUnrelated {
		return Result{}, ErrUnrelated
	}
	args := []string{"merge", "--no-ff", "--no-commit"}
	if opts.AllowUnrelated {
		args = append(args, "--allow-unrelated-histories")
	}
	args = append(args, sourceHash)
	if _, err := e.run(ctx, dir, args...); err != nil {
		conflicts, conflictErr := e.conflictPaths(ctx, dir)
		if conflictErr != nil {
			return Result{}, fmt.Errorf("merge: %w", err)
		}
		if len(conflicts) > 0 {
			return Result{Conflicts: conflicts}, &MergeConflictError{Paths: conflicts}
		}

		return Result{}, fmt.Errorf("merge: %w", err)
	}
	output, err := e.run(ctx, dir, "commit", "-m", message)
	if err != nil {
		// MERGE_HEAD stays in place so AbortMerge can restore the target.
		return Result{}, fmt.Errorf("commit merge: %w", err)
	}
	head, err := e.headCommit(ctx, dir)
	if err != nil {
		return Result{}, err
	}

	return Result{State: "merged", Output: output, Commit: head}, nil
}

func (e *Engine) mergeTargets(ctx context.Context, opts MergeOptions) (string, string, string, error) {
	dir, err := e.worktreeDir(ctx, opts.Target)
	if err != nil {
		return "", "", "", err
	}
	if _, code, err := e.runStatus(ctx, dir, "symbolic-ref", "-q", "HEAD"); err != nil || code != 0 {
		return "", "", "", ErrDetachedHead
	}
	sourceHash, err := e.resolveRef(ctx, dir, opts.Source)
	if err != nil {
		return "", "", "", err
	}
	targetHead, err := e.headCommit(ctx, dir)
	if err != nil {
		return "", "", "", err
	}
	ahead, _ := e.countRange(ctx, dir, targetHead, sourceHash)
	if targetHead == sourceHash || ahead == 0 {
		return "", "", "", ErrAlreadyUpToDate
	}

	return dir, targetHead, sourceHash, nil
}

// AbortMerge restores a pending regular merge or squash. A squash has no
// MERGE_HEAD, so it falls back to the recorded pre-squash reset.
func (e *Engine) AbortMerge(ctx context.Context, targetPath string) (Result, error) {
	dir, err := e.worktreeDir(ctx, targetPath)
	if err != nil {
		return Result{}, err
	}
	gitDir, err := e.read(ctx, dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return Result{}, fmt.Errorf("resolve git directory: %w", err)
	}
	gitDir = filepath.Clean(strings.TrimSpace(gitDir))
	if fileExists(filepath.Join(gitDir, "MERGE_HEAD")) {
		output, err := e.run(ctx, dir, "merge", "--abort")
		if err != nil {
			return Result{}, fmt.Errorf("abort merge: %w", err)
		}

		return Result{State: "succeeded", Output: joinOutput("aborted merge; target restored", output)}, nil
	}

	return e.AbortSquash(ctx, targetPath)
}

var _ error = (*MergeConflictError)(nil)
