package gitflow

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ErrMainWorktree means the request targets the main worktree, which cannot be
// removed through Git.
var ErrMainWorktree = errors.New("the main worktree cannot be deleted")

// ErrBranchCheckedOut means a branch is still checked out in a worktree.
var ErrBranchCheckedOut = errors.New("the branch is checked out in a worktree")

// ErrBranchNotMerged means a safe branch deletion would lose commits.
var ErrBranchNotMerged = errors.New("the branch has commits that are not merged")

// WorktreeDeletion describes the impact of removing one linked worktree and
// its local branch.
type WorktreeDeletion struct {
	Path      string   `json:"path"`
	Branch    string   `json:"branch"`
	Main      bool     `json:"main"`
	Dirty     bool     `json:"dirty"`
	Conflicts []string `json:"conflicts"`
	Base      string   `json:"base,omitempty"`
	Unmerged  int      `json:"unmerged"`
	Reason    string   `json:"reason,omitempty"`
}

// BranchDeletion describes the impact of deleting one local branch that has no
// worktree.
type BranchDeletion struct {
	Branch       string `json:"branch"`
	Commit       string `json:"commit"`
	WorktreePath string `json:"worktreePath,omitempty"`
	Merged       bool   `json:"merged"`
	Base         string `json:"base,omitempty"`
	Unmerged     int    `json:"unmerged"`
	Reason       string `json:"reason,omitempty"`
}

// WorktreeDeletion previews removing a linked worktree together with its local
// branch. It never considers remote branches.
func (e *Engine) WorktreeDeletion(ctx context.Context, worktreePath string) (WorktreeDeletion, error) {
	project, dir, err := e.deletionTarget(ctx, worktreePath)
	if err != nil {
		return WorktreeDeletion{}, err
	}
	entries, err := e.worktreeList(ctx, project.MainWorktree)
	if err != nil {
		return WorktreeDeletion{}, err
	}
	entry, ok := findWorktree(entries, dir)
	if !ok {
		return WorktreeDeletion{}, fmt.Errorf("%w: %s is not a linked worktree", ErrInvalidInput, dir)
	}
	state := e.worktreeState(ctx, entry)
	deletion := WorktreeDeletion{
		Path:      dir,
		Branch:    entry.Branch,
		Main:      samePath(dir, project.MainWorktree),
		Dirty:     state.Dirty,
		Conflicts: state.Conflicts,
	}
	if deletion.Main {
		deletion.Reason = ErrMainWorktree.Error()

		return deletion, nil
	}
	if entry.Branch == "" {
		return deletion, nil
	}
	base := ""
	for _, candidate := range entries {
		if samePath(candidate.Path, project.MainWorktree) {
			base = candidate.Branch

			break
		}
	}
	deletion.Base = base
	if base != "" {
		deletion.Unmerged = e.countCommits(ctx, dir, base, entry.Branch)
	}

	return deletion, nil
}

// DeleteWorktree removes a linked worktree. A dirty worktree requires force.
// The local branch is deleted as well; remote branches are never touched.
func (e *Engine) DeleteWorktree(ctx context.Context, worktreePath string, force bool) (Result, error) {
	preview, err := e.WorktreeDeletion(ctx, worktreePath)
	if err != nil {
		return Result{}, err
	}
	if preview.Main {
		return Result{}, ErrMainWorktree
	}
	if preview.Dirty && !force {
		return Result{Branch: preview.Branch, State: "dirty"}, ErrWorktreeDirty
	}
	project, err := e.resolveProject(ctx, preview.Path)
	if err != nil {
		return Result{}, err
	}

	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	args = append(args, "--", preview.Path)
	output, err := e.run(ctx, project.MainWorktree, args...)
	if err != nil {
		return Result{Branch: preview.Branch}, fmt.Errorf("remove worktree: %w", err)
	}

	result := Result{
		State:  "succeeded",
		Branch: preview.Branch,
		Output: joinOutput(fmt.Sprintf("removed worktree %s", preview.Path), output),
	}
	if preview.Branch == "" {
		return result, nil
	}
	if err := validateRefName(preview.Branch); err != nil {
		return result, fmt.Errorf("delete branch %s: %w", preview.Branch, err)
	}
	output, err = e.run(ctx, project.MainWorktree, "branch", "-D", preview.Branch)
	if err != nil {
		return result, fmt.Errorf("removed the worktree but could not delete branch %s: %w", preview.Branch, err)
	}
	result.Output = joinOutput(result.Output, output)

	return result, nil
}

// BranchDeletion previews deleting a local branch that is not checked out.
// The safe base is the branch upstream when it exists, otherwise the main
// worktree's HEAD.
func (e *Engine) BranchDeletion(ctx context.Context, projectPath, branch string) (BranchDeletion, error) {
	project, err := e.resolveProject(ctx, projectPath)
	if err != nil {
		return BranchDeletion{}, err
	}
	branch = strings.TrimSpace(branch)
	if err := validateRefName(branch); err != nil {
		return BranchDeletion{}, err
	}
	ref := "refs/heads/" + branch
	commit, err := e.read(ctx, project.MainWorktree, "rev-parse", "--verify", "--quiet", ref)
	if err != nil || strings.TrimSpace(commit) == "" {
		return BranchDeletion{}, fmt.Errorf("%w: %s", ErrUnknownRef, branch)
	}
	deletion := BranchDeletion{Branch: branch, Commit: strings.TrimSpace(commit)}

	entries, err := e.worktreeList(ctx, project.MainWorktree)
	if err != nil {
		return BranchDeletion{}, err
	}
	for _, entry := range entries {
		if entry.Branch == branch {
			deletion.WorktreePath = entry.Path
			deletion.Reason = ErrBranchCheckedOut.Error()

			return deletion, nil
		}
	}

	base := e.branchDeletionBase(ctx, project.MainWorktree, branch)
	deletion.Base = base
	if base == "" {
		return deletion, nil
	}
	_, code, err := e.runStatus(ctx, project.MainWorktree, "merge-base", "--is-ancestor", ref, base)
	if err != nil {
		return BranchDeletion{}, fmt.Errorf("check whether %s is merged: %w", branch, err)
	}
	deletion.Merged = code == 0
	deletion.Unmerged = e.countCommits(ctx, project.MainWorktree, base, branch)
	if deletion.Unmerged > 0 {
		deletion.Merged = false
	}

	return deletion, nil
}

// DeleteBranch removes one local branch. Without force it refuses to delete a
// branch that still has unmerged commits. Remote branches are never touched.
func (e *Engine) DeleteBranch(ctx context.Context, projectPath, branch string, force bool, expectedCommit string) (Result, error) {
	preview, err := e.BranchDeletion(ctx, projectPath, branch)
	if err != nil {
		return Result{}, err
	}
	if preview.Reason != "" {
		return Result{Branch: branch}, ErrBranchCheckedOut
	}
	expectedCommit = strings.TrimSpace(expectedCommit)
	if expectedCommit != "" && expectedCommit != preview.Commit {
		return Result{Branch: branch}, ErrTipChanged
	}
	if !preview.Merged && !force {
		return Result{Branch: branch, State: "unmerged"}, fmt.Errorf("%w: %s has %d unmerged commits", ErrBranchNotMerged, branch, preview.Unmerged)
	}
	project, err := e.resolveProject(ctx, projectPath)
	if err != nil {
		return Result{}, err
	}
	output, err := e.run(ctx, project.MainWorktree, "branch", "-D", branch)
	if err != nil {
		return Result{Branch: branch}, fmt.Errorf("delete branch %s: %w", branch, err)
	}

	return Result{
		State:  "succeeded",
		Branch: branch,
		Output: joinOutput(fmt.Sprintf("deleted branch %s", branch), output),
	}, nil
}

func (e *Engine) deletionTarget(ctx context.Context, worktreePath string) (ProjectRef, string, error) {
	dir, err := e.worktreeDir(ctx, worktreePath)
	if err != nil {
		return ProjectRef{}, "", err
	}
	project, err := e.resolveProject(ctx, dir)
	if err != nil {
		return ProjectRef{}, "", err
	}

	return project, dir, nil
}

func findWorktree(entries []worktreeEntry, path string) (worktreeEntry, bool) {
	for _, entry := range entries {
		if samePath(entry.Path, path) {
			return entry, true
		}
	}

	return worktreeEntry{}, false
}

func (e *Engine) branchDeletionBase(ctx context.Context, dir, branch string) string {
	format := "%(upstream:short)"
	output, err := e.read(ctx, dir, "for-each-ref", "--format="+format, "refs/heads/"+branch)
	if err == nil {
		if upstream := strings.TrimSpace(output); upstream != "" {
			if _, err := e.resolveRef(ctx, dir, upstream); err == nil {
				return upstream
			}
		}
	}
	output, err = e.read(ctx, dir, "symbolic-ref", "--short", "--quiet", "HEAD")
	if err != nil {
		return ""
	}

	return strings.TrimSpace(output)
}

// countCommits counts commits reachable from branch but not from base.
func (e *Engine) countCommits(ctx context.Context, dir, base, branch string) int {
	if base == "" || branch == "" {
		return 0
	}
	output, err := e.read(ctx, dir, "rev-list", "--count", base+".."+branch)
	if err != nil {
		return 0
	}
	value := strings.TrimSpace(output)
	if value == "" {
		return 0
	}
	count := 0
	for _, r := range value {
		if r < '0' || r > '9' {
			return 0
		}
		count = count*10 + int(r-'0')
	}

	return count
}
