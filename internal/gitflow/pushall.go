package gitflow

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// PushCandidate is one worktree in the batch-push preview. Only clean
// worktrees with a branch and a usable remote are eligible.
type PushCandidate struct {
	Path     string `json:"path"`
	Branch   string `json:"branch"`
	Action   string `json:"action"`
	Upstream string `json:"upstream,omitempty"`
	Remote   string `json:"remote,omitempty"`
	Dirty    bool   `json:"dirty"`
	Detached bool   `json:"detached"`
	Ahead    int    `json:"ahead,omitempty"`
	Behind   int    `json:"behind,omitempty"`
	Eligible bool   `json:"eligible"`
	Reason   string `json:"reason,omitempty"`
}

// PushAllPreview lists the project's worktrees for the batch-push dialog.
// Dirty worktrees stay visible but are not eligible.
type PushAllPreview struct {
	Remotes   []string        `json:"remotes"`
	Worktrees []PushCandidate `json:"worktrees"`
}

// PushAll previews every worktree of a project for a batch push. It never
// changes a ref and never contacts a remote.
func (e *Engine) PushAllPreview(ctx context.Context, projectPath string) (PushAllPreview, error) {
	project, err := e.resolveProject(ctx, projectPath)
	if err != nil {
		return PushAllPreview{}, err
	}
	if project.MainWorktree == "" {
		return PushAllPreview{}, fmt.Errorf("%w: project has no checkout", ErrUnknownRepository)
	}
	entries, err := e.worktreeList(ctx, project.MainWorktree)
	if err != nil {
		return PushAllPreview{}, err
	}
	remotes, err := e.remotes(ctx, project.MainWorktree)
	if err != nil {
		return PushAllPreview{}, err
	}
	preview := PushAllPreview{Remotes: remotes, Worktrees: make([]PushCandidate, 0, len(entries))}
	for _, entry := range entries {
		preview.Worktrees = append(preview.Worktrees, e.pushCandidate(ctx, entry, remotes))
	}
	sort.SliceStable(preview.Worktrees, func(i, j int) bool {
		left, right := preview.Worktrees[i], preview.Worktrees[j]
		if left.Path == project.MainWorktree {
			return true
		}
		if right.Path == project.MainWorktree {
			return false
		}
		return left.Path < right.Path
	})
	return preview, nil
}

func (e *Engine) pushCandidate(ctx context.Context, entry worktreeEntry, remotes []string) PushCandidate {
	state := e.worktreeState(ctx, entry)
	candidate := PushCandidate{
		Path:     entry.Path,
		Branch:   entry.Branch,
		Dirty:    state.Dirty,
		Detached: entry.Branch == "",
	}
	if len(remotes) == 0 {
		candidate.Reason = ErrNoRemotes.Error()
		return candidate
	}
	if candidate.Detached {
		candidate.Reason = "HEAD is detached"
		return candidate
	}
	if candidate.Dirty {
		candidate.Reason = "worktree has uncommitted changes"
		return candidate
	}

	upstream, err := e.upstreamName(ctx, entry.Path)
	if err != nil {
		candidate.Reason = err.Error()
		return candidate
	}
	candidate.Upstream = upstream
	configured, err := e.branchRemote(ctx, entry.Path, entry.Branch, upstream)
	if err != nil {
		candidate.Reason = err.Error()
		return candidate
	}
	remote := configured
	if remote == "" || remote == "." {
		switch {
		case containsString(remotes, "origin"):
			remote = "origin"
		case len(remotes) == 1:
			remote = remotes[0]
		}
	}
	if remote == "" || !validRemoteName(remote) || !containsString(remotes, remote) {
		candidate.Reason = "choose a remote for this branch"
		return candidate
	}
	candidate.Remote = remote
	if upstream == "" {
		candidate.Action = "publish"
	} else {
		candidate.Action = "push"
		if hash, hashErr := e.upstreamCommit(ctx, entry.Path); hashErr == nil {
			if ahead, behind, countErr := e.aheadBehind(ctx, entry.Path, "HEAD", hash); countErr == nil {
				candidate.Ahead = ahead
				candidate.Behind = behind
			}
		}
	}
	candidate.Eligible = true
	return candidate
}

// PushAll pushes the selected clean worktrees one after another. Each branch is
// independent: a rejected branch does not stop the others, and no push ever
// forces or deletes a remote ref.
func (e *Engine) PushAll(ctx context.Context, projectPath string, paths []string) (Result, error) {
	if len(paths) == 0 {
		return Result{}, fmt.Errorf("%w: select at least one worktree", ErrInvalidInput)
	}
	preview, err := e.PushAllPreview(ctx, projectPath)
	if err != nil {
		return Result{}, err
	}
	known := make(map[string]PushCandidate, len(preview.Worktrees))
	for _, candidate := range preview.Worktrees {
		known[filepath.Clean(candidate.Path)] = candidate
	}
	selected := make(map[string]bool, len(paths))
	for _, path := range paths {
		absolute, err := filepath.Abs(strings.TrimSpace(path))
		if err != nil {
			return Result{}, fmt.Errorf("%w: %s", ErrInvalidInput, path)
		}
		cleaned := filepath.Clean(absolute)
		if _, ok := known[cleaned]; !ok {
			return Result{}, fmt.Errorf("%w: %s is not a worktree of this project", ErrInvalidInput, path)
		}
		selected[cleaned] = true
	}

	var lines []string
	failures := 0
	total := 0
	for _, candidate := range preview.Worktrees {
		if !selected[filepath.Clean(candidate.Path)] {
			continue
		}
		total++
		if err := ctx.Err(); err != nil {
			return Result{State: "failed", Output: strings.Join(lines, "\n")}, err
		}
		if !candidate.Eligible {
			failures++
			lines = append(lines, fmt.Sprintf("skipped %s: %s", worktreeLabel(candidate), candidate.Reason))
			continue
		}
		pushResult, pushErr := e.Push(ctx, candidate.Path, candidate.Upstream == "", candidate.Remote)
		if pushErr != nil {
			failures++
			lines = append(lines, fmt.Sprintf("failed %s: %v", worktreeLabel(candidate), pushErr))
			continue
		}
		lines = append(lines, "ok: "+pushSummary(candidate.Branch, candidate.Remote, pushResult.Output))
	}

	result := Result{State: "succeeded", Output: strings.Join(lines, "\n")}
	if failures > 0 {
		result.State = "partial"
		return result, fmt.Errorf("batch push finished with %d of %d branches failed", failures, total)
	}
	return result, nil
}

func worktreeLabel(candidate PushCandidate) string {
	if candidate.Branch != "" {
		return candidate.Branch
	}
	return filepath.Base(candidate.Path)
}
