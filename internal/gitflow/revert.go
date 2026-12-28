package gitflow

import (
	"context"
	"fmt"
	"strings"
)

// Revert discards the changes of one path. An unstaged revert restores the
// working tree from the index, so an already staged version stays staged. A
// staged revert restores the index and the working tree from HEAD and therefore
// discards both sides. Untracked files are refused; their content has no index
// or HEAD version to restore.
func (e *Engine) Revert(ctx context.Context, worktreePath, file, oldPath string, staged bool) (Result, error) {
	dir, err := e.worktreeDir(ctx, worktreePath)
	if err != nil {
		return Result{}, err
	}
	if err := e.ensureMutable(ctx, dir); err != nil {
		return Result{}, err
	}
	cleaned, ok := cleanFilePath(file)
	if !ok {
		return Result{}, fmt.Errorf("%w: file must be a relative path inside the worktree", ErrInvalidInput)
	}
	paths := []string{cleaned}
	if strings.TrimSpace(oldPath) != "" {
		previous, ok := cleanFilePath(oldPath)
		if !ok {
			return Result{}, fmt.Errorf("%w: old path must be a relative path inside the worktree", ErrInvalidInput)
		}
		if previous != cleaned {
			paths = append([]string{previous}, paths...)
		}
	}

	changes, err := e.Changes(ctx, dir)
	if err != nil {
		return Result{}, err
	}
	matched := false
	for _, change := range changes {
		if change.Path != cleaned {
			continue
		}
		if change.Untracked {
			return Result{}, fmt.Errorf("%w: %s is untracked", ErrNotRevertable, cleaned)
		}
		if staged {
			if change.Staged {
				matched = true
			}

			continue
		}
		if change.Unstaged {
			matched = true
		}
	}
	if !matched {
		return Result{}, fmt.Errorf("%w: %s has no %s changes", ErrNotRevertable, cleaned, revertScope(staged))
	}

	args := []string{"restore"}
	if staged {
		if _, code, err := e.runStatus(ctx, dir, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err != nil || code != 0 {
			return Result{}, ErrNoCommit
		}
		args = append(args, "--source=HEAD", "--staged", "--worktree")
	} else {
		args = append(args, "--worktree")
	}
	args = append(args, "--")
	args = append(args, paths...)
	if _, err := e.run(ctx, dir, args...); err != nil {
		return Result{}, fmt.Errorf("revert %s: %w", cleaned, err)
	}

	return Result{
		State:  "succeeded",
		Output: fmt.Sprintf("reverted %s", strings.Join(paths, ", ")),
	}, nil
}

func revertScope(staged bool) string {
	if staged {
		return "staged"
	}

	return "working tree"
}
