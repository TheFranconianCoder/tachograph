# 0002 — Git workflow safety boundaries

**Status:** accepted

**Date:** 2026-11-26

## Context

Tachograph started as a read-only recorder. The project Git workflow adds staging, commits, network
operations, history rewrites and a squash merge into a real worktree. Those actions can destroy
uncommitted work, publish history or leave a repository mid-operation. The recorder must never
snapshot a half-finished mutation, and a slow or failing network operation must not turn into a
background surprise.

The workflow plan documents the full surface in
[`../plans/2026-11-15-git-workflow.md`](../plans/2026-11-15-git-workflow.md).

## Decision

### No background network

Fetch, pull and push run only when the user or the CLI asks for them. There is no startup fetch, no
interval and no watched remote. The UI reads local refs until an explicit fetch updates them.

### Never force

Push never uses `--force`, `--force-with-lease` or `--mirror`, and it never deletes a remote branch.
A non-fast-forward rejection is reported with the captured Git output. The tip-only combine rewrite
requires an explicit opt-in when the selected commits already exist upstream. Pull is fast-forward
only: a diverged branch stops instead of creating a merge commit or rebasing.

### No automatic conflict resolution

A conflicted squash lists the unmerged paths and offers abort. Tachograph does not choose sides,
mark files resolved, stage as resolved, continue the merge or continue a rebase. Stage, unstage and
commit are rejected while a squash or another Git operation is pending. Finishing the operation is a
terminal task.

### Both merge directions

The merge engine accepts any target worktree and any source ref. The UI starts a feature-into-main
merge from a branch or worktree row and a main-into-worktree merge from a worktree row. The reverse
direction keeps a parallel worktree current and preselects a merge commit; a squash would replay the
main history as one commit on the feature branch. The main branch is excluded from every branch and
worktree cleanup offer.

### Checkpoint before mutation

Pull, squash, merge, combine and abort take a labelled checkpoint snapshot before they touch the
target (`pre-pull`, `pre-squash …`, `pre-merge …`, `pre-combine`). A clean worktree has nothing new to
record and produces an empty checkpoint; any other snapshot error aborts before Git mutates the
worktree.

### Shared snapshot gate

The recorder and the Git operation manager share one read/write gate per worktree. Snapshots take the
read lock, while stage, unstage, commit, pull, squash, combine and abort take the write lock. Fetch
and push only move refs and stay ungated. This prevents a snapshot from observing a half-updated
index, checkout or staged squash.

### Squash abort semantics

`git merge --squash --no-commit` creates `SQUASH_MSG` and staged changes but no `MERGE_HEAD`, so
`git merge --abort` is unavailable. Abort is `git reset --hard <pre-squash HEAD>` recorded before the
merge. It restores tracked content and removes staged additions from the squash; it does not remove
untracked files the user created after the conflict. The UI states that caveat and styles abort as a
danger action.

## Consequences

- A user can stop at every risky boundary and finish the remaining Git work in a normal terminal.
- The recorder keeps a consistent view of every worktree and never records an in-between state.
- Published history is only rewritten after an explicit, per-operation decision.
- The UI cannot recover a squash conflict by itself; that limit is intentional and documented in the
  conflict banner.
