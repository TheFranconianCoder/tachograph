# Recording and history

Tachograph records the states between commits. A snapshot is a complete tree of one worktree at a
point in time, stored as a commit in a dedicated history repository. The project's own branches,
index, and reflog are never touched.

The recorder is the authoritative writer. `watchexec` and polling only decide *when* a snapshot is
taken; they never write repository data themselves.

---

## What is recorded

- Tracked and untracked files that Git would add to the worktree, except ignored paths.
- Deletions and renames, because a snapshot stages the whole worktree with `git add -A`.
- The branch and `HEAD` that were checked out when the snapshot was taken, in the commit message.
- A complete tree per snapshot. Git deduplicates unchanged blobs, so consecutive snapshots share
  their object storage.

The project's `.gitignore` rules apply because the history placeholder points its `core.worktree` at
the real worktree. The history repository adds its own `info/exclude` entries:

```text
/.git
/.jj
.env
.env.local
.env.*.local
*.pem
*.key
```

Lifecycle-copied files are added to the same exclude file so they do not become part of a snapshot.
The exact `.env` pattern leaves files such as `.env.example` trackable.

---

## History store layout

One history repository is created per project. Every project worktree gets a linked-worktree
placeholder inside it.

```text
~/.local/share/tachograph/history/thought-keeper-3c0903a6/
├── repo/                                  shared object store; admin worktree only
│   └── .git/
├── worktrees/
│   ├── thought-keeper-652d21d7/           placeholder, contains only .git
│   │   └── core.worktree = /home/me/Code/thought-keeper
│   └── thought-keeper-feature-x-a1b2c3d4/ placeholder
│       └── core.worktree = /home/me/Code/thought-keeper--feature-x
└── labels.json                            optional snapshot labels
```

Each placeholder has its own index, `HEAD`, and branch `wt/<worktree-dir>`. All placeholders share
the history repository's object store. The real worktree is never duplicated.

Names use `<slug>-<8 hex>`: the slug comes from the project or worktree directory, the hash is the
first eight hex characters of SHA-1 over the absolute common Git directory or worktree path. The hash
is the stable identity; the slug exists to keep paths readable.

---

## Ensuring a store

`history.Store.Ensure` is idempotent. It resolves the worktree with Git, derives the project and
worktree identities, creates the history repository if needed, and creates or reuses the placeholder.

When the history repository is new:

```bash
git init -b main
git config extensions.worktreeConfig true
git config user.name Tachograph
git config user.email tachograph@localhost
git config commit.gpgsign false
git commit --allow-empty -m "base: history initialized"
```

When the placeholder is new:

```bash
git worktree add --no-checkout -b wt/<worktree-dir> <placeholder>
git config --worktree core.worktree <real-worktree>
git config --worktree local-history.worktree <real-worktree>
git config --worktree local-history.project <project-id>
git config --worktree local-history.branch <branch>
git config --worktree local-history.historyBranch wt/<worktree-dir>
```

`extensions.worktreeConfig` is what allows each placeholder to carry a different `core.worktree`.
The project repository is not involved in any of these commands.

---

## Trigger pipeline

### watchexec (primary)

One watchexec process per project watches every worktree path of that project:

```text
watchexec --only-emit-events --quiet \
  --watch <worktree-a> --watch <worktree-b> \
  --project-origin <main-worktree> \
  --debounce 1.5s \
  --ignore .git --ignore node_modules ...
```

Events are JSON batches with absolute paths. The manager maps each path to the longest watched
worktree path that contains it and calls `supervisor.Trigger(path)`. One process per project keeps
the process count low while still covering every worktree.

If watchexec exits, the manager restarts it with exponential backoff from one second to one minute.
A process that ran for at least 30 seconds resets the backoff.

### Polling (fallback and liveness)

Every supervised worktree has a poll schedule:

- Active worktree: every `watcher.pollIntervalMs` (default 10 seconds).
- Idle worktree: backs off to `watcher.pollIntervalMaxMs` (default 120 seconds).
- With a live watcher, the interval stays at the maximum because polling is only a liveness check.

`ErrNoChanges` doubles the interval up to the maximum. A recorded snapshot returns to the active
interval, or to the maximum when a watcher is live.

### Hibernation

After `watcher.hibernateAfterMs` (default 5 minutes, `0` disables) without a snapshot, the project's
watchexec process is stopped and its worktrees move to the slow poll. The next poll that finds a
change records a snapshot and starts the watcher again. At startup only projects with recent
activity get a watcher immediately; the last activity comes from `activity.json`, or from the newest
snapshot when the state file does not exist yet.

A revert is treated like a change even though it bypasses the watcher: it wakes a hibernated watcher
and triggers a snapshot immediately.

An idle worktree's play button in the project list (and `POST /api/v1/worktrees/activate` with the
worktree path) wakes the project's watcher and triggers a snapshot attempt for every worktree in the
project. Worktrees without changes record nothing.

### Scheduling and workers

`recorder.Supervisor` owns a heap-free schedule of the next poll per worktree and a pool of four
workers. A trigger that arrives while a snapshot is running is folded into exactly one follow-up run.
Each worktree has a `busy` flag, so two workers never snapshot the same path at the same time.

Snapshots take the read side of the per-worktree `snapshotgate`. Mutating Git operations take the
write side. The gate is what prevents a snapshot from seeing a half-finished index or checkout.

---

## Snapshot algorithm

`Recorder.Snapshot` runs under the project repository lock:

1. **Check `index.lock` while initializing.** A checkout that still owns the index returns
   `ErrWorktreeBusy`; the supervisor retries after one second.
2. **Detect the initialization baseline.** A missing baseline means there is no completed
   initialization yet; for a managed linked worktree, the first snapshot is still part of the
   source-copy window.
3. **Stage the worktree:**

   ```bash
   git -C <placeholder> add -A --ignore-errors
   ```

   If Git reports a nested repository without a commit, those paths are added to the history
   `info/exclude` and the add is retried once.

4. **Compare the index with the last snapshot:**

   ```bash
   git -C <placeholder> diff --cached --numstat
   ```

   An empty result returns `ErrNoChanges`. During initialization, an empty fresh worktree is retried
   until the adoption window expires, because the checkout may not have written its first files yet.

5. **End the initialization window when real work starts.** A staged change that only adds files stays
   hidden. A modification, deletion, rename, or type change closes the window before the commit, so
   the change stays visible.

6. **Read the current project branch and `HEAD`** so the message describes the state that was
   actually recorded.

7. **Commit the snapshot:**

   ```bash
   git -C <placeholder> commit -m "snap: <RFC3339> [<branch>@<head>]"
   ```

8. **Resolve the hash and the cumulative diff stats:**

   ```bash
   git -C <placeholder> rev-parse HEAD
   git -C <placeholder> diff --numstat <initialization-baseline> HEAD
   ```

   The statistics cover every visible snapshot since initialization. The main worktree deliberately
   stays without statistics because it is the source tree.

The base commit is `base: history initialized`. Every recorded snapshot starts with `snap: `;
compaction may additionally insert an `archive:` root.

---

## Initialization window

A freshly created linked worktree is not useful history yet: the checkout and setup step create many
files, and every intermediate state would otherwise appear as a user change.

For a new placeholder, `Ensure` records these per-worktree config values:

- `local-history.initAt` — when the store was created.
- `local-history.initDone` — whether the window is closed.
- `local-history.initSnapshotAt` — the first initialization snapshot.

The window opens only when the worktree is still fresh: it has a live `index.lock`, or its `.git`
file was modified within two minutes. An existing, fully checked-out worktree skips the open window;
its first snapshot becomes the baseline.

While the window is open:

- Addition-only snapshots advance the baseline in
  `refs/tachograph/init/<worktree-dir>`.
- The first modification, deletion, rename, or type change closes the window.
- The window also closes after ten minutes, or when an empty worktree has been waiting longer than
  the two-minute adoption window.
- The main worktree never opens an initialization window and keeps its complete history.

The timeline for a linked worktree starts at the initialization baseline, so the hidden source copy
is not shown as user work. Stores created before this marker existed use a read-time fallback: a
leading run of addition-only snapshots with short gaps is treated as initialization. The fallback
runs only below a `base:` root; an `archive:` root is a retained state and is never mistaken for an
initialization marker.

---

## Timeline

`Recorder.Timeline` reads the worktree branch newest first:

```bash
git -C <placeholder> log --format=%H%x00%aI%x00%s \
  --max-count=<limit+1> --skip=<offset> \
  <lower-bound>..HEAD [-- <pathspec>]
```

- The default page size is 50; the maximum is 200.
- A file filter is a case-sensitive substring match over the complete relative path. Git wildcard
  characters in the filter are escaped and treated literally, so `foo` matches `src/foo` and
  `foo.txt`.
- The lower bound is the initialization baseline for linked worktrees; the main worktree has no lower
  bound.

A snapshot detail lists changed files and renders the patch:

```bash
git -C <placeholder> diff-tree --no-commit-id --name-status -r <parent> <hash>
```

Base and archive roots are states, not changes: they have no file list or patch of their own.

### Ranges and the all view

- **Range**: select two snapshots. The patch starts at the parent of the older selection, so the
  oldest selected change is included. The endpoints must be on the same timeline.
- **All**: renders the combined change from the initialization baseline to the newest snapshot. The
  newest snapshot is resolved per request, so the view follows new snapshots while it is open.

### Diff rendering

Patches go through the shared `diffview.Renderer`, which chooses:

- **delta** when detected first in `auto` mode,
- **difftastic** otherwise in `auto` mode,
- **git diff** when neither is available or the configured tool is missing.

Git's own diff runs with `--find-renames --unified=1 --no-color --no-ext-diff --no-textconv`, plus
`--cached` for the index and `--no-index -- /dev/null <file>` for an untracked file. Delta receives
the unified diff on stdin and is invoked with `--paging=never --no-gitconfig` and theme colors.
Difftastic runs as Git's external diff through `GIT_EXTERNAL_DIFF`.

A patch is capped at 500 files and 256 KiB. The UI labels the renderer and warns when the patch was
truncated.

---

## Revert

Revert writes the inverse of a selected snapshot or range into the real worktree:

1. Resolve the endpoints and verify that the older one is an ancestor of the newer one.
2. Take the parent of the oldest selected snapshot as the restore base. If it has no parent, use
   Git's empty tree.
3. List the changed paths between the base and the newer endpoint.
4. Restore modified and deleted files from the base commit. Delete files that were added in the
   selection. Files outside the selection stay untouched.
5. Skip submodules, refuse paths outside the worktree, and never write through a symlinked parent.
6. Record a new snapshot immediately.

The restore does not call `git checkout` or `git restore`. It reads blobs with
`ls-tree`/`cat-file --batch` and writes each file with a temporary file plus `rename`, so a partial
write cannot replace a good file. Symlinks are restored as symlinks. Revert refuses a selection with
more than 500 changed files and asks for a smaller range.

---

## Labels

Every visible snapshot can carry a short label (up to 120 characters). Labels are stored in
`labels.json` next to the project's history repository, keyed by the full commit hash. A short hash
or deep link is resolved with `rev-parse --verify <hash>^{commit}` before the label is written.

Compaction remaps labels onto rewritten commit hashes and drops labels for snapshots that no longer
exist. A label never changes the commit itself.

---

## Retention and compaction

The compaction job runs after a short startup delay (at most one minute) and then every
`history.compaction.interval` (default one hour). For each history branch it builds a retention plan from the commit dates:

| Tier | Default | Rule |
| --- | --- | --- |
| Everything | 24 hours | Keep every snapshot. |
| Hourly | 7 days | Keep one snapshot per hour. |
| Daily | 30 days | Keep one snapshot per day. |
| Weekly | 90 days | Keep one snapshot per week. |
| Minimum | 50 commits | Always keep the newest N commits. |
| Tip | always | Never drop the newest commit. |

`maxAge: 0` keeps the weekly tier forever. The initialization prefix, from the branch root through
the baseline in `refs/tachograph/init/<worktree-dir>`, is immutable: retention only thins the visible
snapshots above it.

With `archive: true`, the state immediately before the first kept visible snapshot becomes an
`archive: <RFC3339>` root. The archive root is parented on the last protected commit, never on an
emptied base root. The old state therefore survives even when its intermediate snapshots do not.

Rewritten commits reuse the original tree and commit dates:

```bash
git -C <repo> commit-tree <tree> -p <parent> -m <message>
# with GIT_AUTHOR_DATE and GIT_COMMITTER_DATE set to the original date
git -C <repo> update-ref <ref> <new-tip> <old-tip>
```

The `update-ref` compare-and-swap refuses to overwrite a branch that moved during compaction. After a
rewrite, labels are remapped, the reflog is expired, and objects are pruned:

```bash
git -C <repo> reflog expire --expire=now --all
git -C <repo> gc --prune=now --quiet
```

When nothing was rewritten, `git gc --auto` packs loose objects cheaply. The recorder counters are
resynchronized after a rewrite; the tip tree is unchanged, so the next snapshot is unaffected.

---

## Recorder state

The supervisor reports one of these states per worktree:

- `watching` — a watchexec process is live.
- `polling` — the poll schedule is active.
- `idle` — the watcher was hibernated and the worktree is on the slow poll.
- `paused` — recording is paused.
- `error` — the last snapshot failed.

The tray folds these into one icon state: watching wins over polling, polling over idle, and a paused
recorder shows idle. The newest cumulative diffstats per worktree are persisted in `activity.json`
and restored on startup. A late snapshot event never replaces a newer timestamp, count or diffstats,
so the project list always shows the current snapshot. The main worktree stays without `+/-`
statistics because it is the source tree.

---

## Removing a worktree

When the real directory is gone, the next scan:

1. Stops the worktree's supervisor entry and drops its last-active timestamp and diffstats.
2. Removes the placeholder and prunes the history repository's worktrees.
3. Deletes the snapshot branch and the initialization baseline ref.
4. Removes the whole project store when no `wt/` branch is left; otherwise expires the reflog and
   runs `git gc --prune=now`.

Stale `git worktree list` entries that Git marks as prunable are ignored. Recreating a worktree at
the same path starts a fresh history store.

---

## Limits

| Limit | Value |
| --- | --- |
| Timeline page | 50 default, 200 maximum |
| Snapshot file list | 500 files |
| Rendered patch | 256 KiB |
| Revert selection | 500 changed files |
| Snapshot timeout | 30 seconds |
| Worktree busy retry | 1 second |
| Snapshot error backoff | 30 seconds |
| Initialization maximum window | 10 minutes |
| Adoption window | 2 minutes |
| Initialization settle delay | 5 seconds |

---

## Related documentation

- [Architecture](architecture.md) — process model, discovery, status, and API.
- [Git integration](git-integration.md) — exact Git commands and safety boundaries.
- [ADR 0001](adr/0001-immutable-initialization-prefix.md) — why the initialization prefix is
  immutable.
