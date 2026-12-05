# ADR 0006: Pull gates on tracked modifications, not on worktree dirtiness

## Status

Accepted (2026-12-05)

## Context

Tachograph needs two different answers about a worktree. The status marker, the active-project
filter, the worktree deletion preview and the batch push must know whether the checkout holds
anything Git does not consider committed, including untracked files. Pull, squash and merge only
need to know whether a tracked change would be overwritten or entangled. An untracked file is
allowed unless the incoming change would overwrite it, in which case Git itself refuses the merge.

The inventory exposed only one `dirty` flag, set for every status line including `?`. The Branches
row and the sync dialog used that flag for the pull gate, so an untracked file disabled pull even
though the engine's `targetClean` accepted it. The UI and the engine disagreed about the same
worktree.

## Rules & Solutions

- **Two flags ->** `WorktreeState.dirty` stays broad: any staged, unstaged, unmerged or untracked
  entry. `WorktreeState.modified` is narrow: staged or unstaged changes to tracked files and
  unmerged entries. Untracked files alone leave `modified` false.
- **Broad consumers ->** Dirty markers, the active-project filter, worktree deletion force checks
  and push-all eligibility use `dirty`.
- **Target consumers ->** Pull, squash and merge gate on `modified`, matching the engine's
  `targetClean`. Untracked files do not block a pull; Git rejects an overwrite and the operation
  reports the failure.
- **UI parity ->** The Branches row, the Changes branch bar and the sync dialog use the same
  `modified` flag for their pull controls. Never gate a command on `dirty` when the engine accepts a
  narrower target state.
- **Fresh inventory ->** The Git drawer re-reads the complete inventory when the window regains
  focus. This is a one-shot refresh, not background polling; a stale `modified` flag must not leave
  a pull control disabled after a terminal commit.
