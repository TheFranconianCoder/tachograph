package gitflow

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SquashOptions describes a squash merge into a target worktree.
type SquashOptions struct {
	Target         string
	Source         string
	Message        string
	AllowUnrelated bool
}

// SquashPreview is the read-only plan for one squash merge.
type SquashPreview struct {
	Target           string   `json:"target"`
	Source           string   `json:"source"`
	TargetHead       string   `json:"targetHead"`
	SourceHead       string   `json:"sourceHead"`
	Commits          []Commit `json:"commits"`
	Ahead            int      `json:"ahead"`
	Behind           int      `json:"behind"`
	Clean            bool     `json:"clean"`
	Unrelated        bool     `json:"unrelated"`
	CanFastForward   bool     `json:"canFastForward"`
	SuggestedMessage string   `json:"suggestedMessage,omitempty"`
	Truncated        bool     `json:"truncated"`
}

// SquashConflictError reports unmerged paths after git merge --squash. It
// matches both ErrSquashConflicts and ErrConflicts, and the pending state stays
// in place for AbortSquash.
type SquashConflictError struct {
	Paths []string
}

func (e *SquashConflictError) Error() string {
	if len(e.Paths) == 0 {
		return ErrSquashConflicts.Error()
	}

	return fmt.Sprintf("%s: %s", ErrSquashConflicts, strings.Join(e.Paths, ", "))
}

func (e *SquashConflictError) Is(target error) bool {
	return target == ErrSquashConflicts || target == ErrConflicts
}

// SquashPreview inspects the target and the commits the source contributes.
func (e *Engine) SquashPreview(ctx context.Context, targetPath, source string) (SquashPreview, error) {
	dir, err := e.worktreeDir(ctx, targetPath)
	if err != nil {
		return SquashPreview{}, err
	}
	if label, err := e.operationInProgress(ctx, dir); err != nil {
		return SquashPreview{}, err
	} else if label != "" {
		return SquashPreview{}, fmt.Errorf("%w: %s is in progress; abort it first", ErrOperationPending, label)
	}

	sourceHash, err := e.resolveRef(ctx, dir, source)
	if err != nil {
		return SquashPreview{}, err
	}
	targetHead, err := e.headCommit(ctx, dir)
	if err != nil {
		return SquashPreview{}, err
	}
	ahead, behind := e.countRange(ctx, dir, targetHead, sourceHash)
	commits, truncated, err := e.rangeCommits(ctx, dir, targetHead, sourceHash)
	if err != nil {
		return SquashPreview{}, err
	}
	clean, err := e.targetClean(ctx, dir)
	if err != nil {
		return SquashPreview{}, err
	}
	base, err := e.mergeBase(ctx, dir, targetHead, sourceHash)
	if err != nil {
		return SquashPreview{}, err
	}

	preview := SquashPreview{
		Target:         dir,
		Source:         strings.TrimSpace(source),
		TargetHead:     targetHead,
		SourceHead:     sourceHash,
		Commits:        commits,
		Ahead:          ahead,
		Behind:         behind,
		Clean:          clean,
		Unrelated:      base == "",
		CanFastForward: behind == 0 && ahead > 0,
		Truncated:      truncated,
	}
	if ahead == 1 && len(commits) == 1 {
		message, err := e.commitMessage(ctx, dir, commits[0].Hash)
		if err != nil {
			return SquashPreview{}, err
		}
		preview.SuggestedMessage = message
	}

	return preview, nil
}

// Squash merges the source into the target with one ordinary commit. It never
// creates a merge commit and never resolves conflicts.
func (e *Engine) Squash(ctx context.Context, opts SquashOptions) (Result, error) {
	dir, err := e.worktreeDir(ctx, opts.Target)
	if err != nil {
		return Result{}, err
	}
	message := strings.TrimSpace(opts.Message)
	if message == "" {
		return Result{}, ErrEmptyMessage
	}
	if err := e.ensureMutable(ctx, dir); err != nil {
		return Result{}, err
	}
	if _, code, err := e.runStatus(ctx, dir, "symbolic-ref", "-q", "HEAD"); err != nil || code != 0 {
		return Result{}, ErrDetachedHead
	}
	clean, err := e.targetClean(ctx, dir)
	if err != nil {
		return Result{}, err
	}
	if !clean {
		return Result{}, ErrTargetDirty
	}

	sourceHash, err := e.resolveRef(ctx, dir, opts.Source)
	if err != nil {
		return Result{}, err
	}
	targetHead, err := e.headCommit(ctx, dir)
	if err != nil {
		return Result{}, err
	}
	if sourceHash == targetHead {
		return Result{}, ErrNothingToSquash
	}
	ahead, _ := e.countRange(ctx, dir, targetHead, sourceHash)
	if ahead == 0 {
		return Result{}, ErrNothingToSquash
	}
	base, err := e.mergeBase(ctx, dir, targetHead, sourceHash)
	if err != nil {
		return Result{}, err
	}
	if base == "" && !opts.AllowUnrelated {
		return Result{}, ErrUnrelated
	}

	mergeArgs := []string{"merge", "--squash", "--no-commit"}
	if opts.AllowUnrelated {
		mergeArgs = append(mergeArgs, "--allow-unrelated-histories")
	}
	mergeArgs = append(mergeArgs, sourceHash)
	if _, err := e.run(ctx, dir, mergeArgs...); err != nil {
		conflicts, conflictErr := e.conflictPaths(ctx, dir)
		if conflictErr != nil {
			return Result{}, fmt.Errorf("squash merge: %w", err)
		}
		if len(conflicts) > 0 {
			return Result{Conflicts: conflicts}, &SquashConflictError{Paths: conflicts}
		}

		return Result{}, fmt.Errorf("squash merge: %w", err)
	}

	output, err := e.run(ctx, dir, "commit", "-m", message)
	if err != nil {
		// The staged squash and SQUASH_MSG stay in place so the user can abort
		// and retry after fixing hooks or signing.
		return Result{}, fmt.Errorf("commit squash: %w", err)
	}
	head, err := e.headCommit(ctx, dir)
	if err != nil {
		return Result{}, err
	}
	e.clearSquashState(ctx, dir)

	return Result{State: "succeeded", Output: output, Commit: head}, nil
}

// AbortSquash resets the target to the pre-squash HEAD written by git merge.
func (e *Engine) AbortSquash(ctx context.Context, targetPath string) (Result, error) {
	dir, err := e.worktreeDir(ctx, targetPath)
	if err != nil {
		return Result{}, err
	}
	gitDir, err := e.read(ctx, dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return Result{}, fmt.Errorf("resolve git directory: %w", err)
	}
	gitDir = filepath.Clean(strings.TrimSpace(gitDir))
	if !fileExists(filepath.Join(gitDir, "SQUASH_MSG")) {
		return Result{}, ErrNoPendingSquash
	}
	orig, err := e.read(ctx, dir, "rev-parse", "--verify", "ORIG_HEAD^{commit}")
	if err != nil || strings.TrimSpace(orig) == "" {
		return Result{}, fmt.Errorf("%w: ORIG_HEAD is missing", ErrNoPendingSquash)
	}
	orig = strings.TrimSpace(orig)
	if _, err := e.run(ctx, dir, "reset", "--hard", orig); err != nil {
		return Result{}, fmt.Errorf("abort squash: %w", err)
	}
	e.clearSquashState(ctx, dir)

	return Result{State: "succeeded", Output: "aborted squash; target restored to " + shortHash(orig)}, nil
}

// targetClean allows untracked files; Git rejects an overwrite itself.
func (e *Engine) targetClean(ctx context.Context, dir string) (bool, error) {
	changes, err := e.Changes(ctx, dir)
	if err != nil {
		return false, err
	}
	for _, change := range changes {
		if change.Untracked {
			continue
		}
		if change.Staged || change.Unstaged {
			return false, nil
		}
	}

	return true, nil
}

func (e *Engine) headCommit(ctx context.Context, dir string) (string, error) {
	head, err := e.read(ctx, dir, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", fmt.Errorf("resolve HEAD: %w", err)
	}
	head = strings.TrimSpace(head)
	if head == "" {
		return "", errors.New("resolve HEAD: empty revision")
	}

	return head, nil
}

func (e *Engine) commitMessage(ctx context.Context, dir, hash string) (string, error) {
	message, err := e.read(ctx, dir, "show", "-s", "--format=%B", hash)
	if err != nil {
		return "", fmt.Errorf("read commit message: %w", err)
	}

	return message, nil
}

func (e *Engine) clearSquashState(ctx context.Context, dir string) {
	gitDir, err := e.read(ctx, dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return
	}
	//nolint:errcheck // squash state cleanup is best-effort
	_ = os.Remove(filepath.Join(filepath.Clean(strings.TrimSpace(gitDir)), "SQUASH_MSG"))
}

func shortHash(hash string) string {
	if len(hash) > 10 {
		return hash[:10]
	}

	return hash
}

var _ error = (*SquashConflictError)(nil)
