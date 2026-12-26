# Architecture

Tachograph is a single, CGO-free Go binary that runs a local, tray-resident service and serves an
embedded Svelte PWA on loopback. It records the states between Git commits for every worktree without
writing snapshot branches into the project repository.

The architecture follows from one constraint: the project's Git history must stay untouched. The
recorder therefore owns a separate Git repository per project, and every other subsystem either feeds
that recorder or reads its data.

```text
cmd/tachograph
└── internal/app                 composition root, HTTP server, tray, loops
    ├── discovery                find repositories and worktrees
    ├── history                  Git-backed snapshot store and timeline
    ├── recorder                 per-worktree snapshot schedule
    ├── watcher                  watchexec processes, one per project
    ├── snapshotgate             snapshot/read vs. Git-write locks
    ├── gitflow                  project Git workflow through the Git CLI
    ├── diffview / difft         delta, difftastic, or git diff
    ├── stream                   SSE broadcast hub
    └── web                      embedded PWA
```

---

## Design principles

- **Local first.** The server binds `127.0.0.1` only. There is no cloud, no telemetry, and no
  background network operation.
- **Separate storage.** Snapshots live in a dedicated history repository. The project's branches,
  index, and reflog are never used for recording.
- **Orchestrate, do not reimplement.** Git, `watchexec`, `delta`, and `difftastic` are invoked as
  external tools. Tachograph keeps their behavior instead of approximating it.
- **One coordinator.** A single process owns discovery, scheduling, writes, and status. The UI is a
  client of that process, not a second source of truth.
- **Full snapshots over deltas.** Every SSE frame is a complete status document, and every snapshot
  is a complete tree. A slow or reconnecting client never needs a replay.

---

## Process model

`internal/app.App.Run` starts one HTTP listener and a fixed set of background loops. The process is
either headless (`--headless`) or blocks in the platform tray loop.

| Loop | Cadence | Responsibility |
| --- | --- | --- |
| `scanLoop` | every 2 minutes, plus once at startup | Discover projects and worktrees, ensure history stores, apply lifecycle actions, refresh status. |
| `worktreeWatchLoop` | every 2 seconds | Detect changes below each project's `<common-dir>/worktrees` directory and trigger a debounced rescan. |
| `supervisor.Run` | event driven | Snapshot the worktrees whose scheduled poll is due, or that received a watcher trigger. |
| `dirtyLoop` | every 10 seconds while an SSE client is connected | Run `git status` and read operation markers for the source checkout. |
| `hibernateLoop` | every 15 seconds or faster | Stop watcher processes for projects that have been quiet longer than `watcher.hibernateAfterMs`. |
| `flushActivityLoop` | every 15 seconds | Persist the last-active map and the newest cumulative diffstats per worktree. |
| `compactionLoop` | at most one minute after startup, then every `history.compaction.interval` | Thin old snapshots and reclaim objects. |

The tray loop is separate from the service. When the tray is unavailable, for example on a headless
host, the app logs a warning and keeps serving.

### Startup sequence

1. `app.New` adopts the login shell's `PATH` (ADR 0003) and then loads the config, resolves the
   history root, the diff renderer, the Git engine, and the watcher binary. The adopt step is what
   lets a launcher-started app run Git hooks and find mise-managed tools.
2. It creates the snapshot gate, the recorder supervisor, the Git operation manager, and the SSE hub.
3. `Run` writes a default config when none exists, reconciles the autostart entry, and binds
   `127.0.0.1:<server.port>`.
4. The HTTP server and all background loops start.
5. The UI opens unless `--no-open` is set or `ui.open` is false.
6. Shutdown closes the operation manager, stops the watcher processes, and shuts the HTTP server down
   with a three-second grace period.

---

## Discovery and the durable registry

Discovery has two inputs that deliberately overlap:

1. **Existing history stores.** `history.Store.List` enumerates the placeholders below the history
   root and reads each `config.worktree` directly. This is the durable registry: known projects appear
   immediately, even when no root is configured, and without spawning Git for every known worktree.
2. **Root scan.** `discovery.Scan` walks each configured root to a depth of five, skips heavy
   directories (`.git`, `node_modules`, `dist`, `build`, `.cache`, `.venv`, `target`, and similar),
   and resolves every repository with `git worktree list --porcelain`.

Worktree patterns add a third source: absolute globs or `~/` paths such as `~/worktrees/*` bring in
worktrees whose main repository lives outside every root.

The scan publishes the known stores first, then merges newly discovered projects. New worktrees are
deduplicated by path; only paths that are not already known go through `Ensure` and lifecycle actions.
A worktree whose directory has disappeared is removed from the store, its watcher, last-active
timestamp and diffstats are dropped, and a stale `prunable` entry from `git worktree list` is ignored.

Linked worktrees register themselves between root scans: the metadata watcher fingerprints the
`worktrees/` directory of each project's common Git directory every two seconds. A change waits for a
600 ms debounce and then runs a scan. This is what makes `git worktree add` appear within seconds.

### Identity

- Project ID: first 12 hex characters of SHA-1 over the absolute common Git directory.
- Worktree ID: first 12 hex characters of SHA-1 over the absolute worktree path.
- Directory names: `<slug>-<8 hex>`, where the slug is readable and the hash is the stable identity.
- History branch: `wt/<worktree-dir>`.

Moving a worktree changes its path hash and therefore starts a new history store. This is deliberate:
the path is the identity.

### Active only

The project list can hide inactive projects. A project is active when at least one worktree is dirty,
ahead, or behind, or when the project has a linked worktree besides the main checkout. The filter is
applied in the API before the status payload is built. The unfiltered worktree index still travels
with the status, so a timeline deep link can resolve a project the filter hides.

---

## Status and the event stream

`Status` in `internal/app/server.go` is the public, read-only view of the service. It contains the
recorder state, watcher engine, diff tool, roots, patterns, projects, worktrees, Git operations,
scan state, and configuration summaries.

The UI opens exactly one SSE connection to `GET /api/v1/events`:

- Every connection starts with a complete status snapshot.
- A reconnect fetches a fresh snapshot, so no delta is missed.
- The server sends a heartbeat comment every 20 seconds.
- `notifyStatus` coalesces updates for 120 ms, so a scan that snapshots twenty worktrees produces one
  frame instead of twenty.
- The hub stores only the newest queued message per subscriber. A slow client skips intermediate
  states instead of building a backlog.

The frontend replaces its whole state with each frame. There are no partial patches that could drift.

Each `operations[]` entry in the frame carries only a bounded output preview. The Changes commit
feedback and the Branches Git activity strip render at most two lines of it; a per-entry **Details**
button opens a modal that fetches the full captured output from
`GET /api/v1/git/operations/output?id=<operation-id>`. The response includes a `truncated` flag, so a
hook that exceeded the detail limit is marked instead of silently cut
([ADR 0005](adr/0005-operation-output-preview-and-detail.md)).

The newest cumulative diffstats per worktree are persisted in
`$XDG_STATE_HOME/tachograph/activity.json` and restored on startup, so the project list shows the
`+/-` numbers immediately after a restart.

`dirtyLoop` refreshes the real checkout, not the snapshot store. It runs only while a UI is connected
and uses `git status --porcelain=v2 --branch` plus the presence of `SQUASH_MSG`, `MERGE_HEAD`,
`CHERRY_PICK_HEAD`, and rebase directories.

---

## HTTP API

`internal/app/server.go` registers the API under `/api/v1`. The main groups are:

| Group | Examples |
| --- | --- |
| Service | `/status`, `/health`, `/events` |
| Discovery | `/projects`, `/roots`, `/patterns`, `/scan`, `/lifecycle` |
| Timeline | `/timeline`, `/snapshot`, `/range`, `/worktree-diff`, `/snapshot/label`, `/revert` |
| Git | `/git`, `/git/graph`, `/git/compare`, `/git/commit`, `/git/changes`, `/git/stage`, `/git/revert`, `/git/ignore`, `/git/push`, `/git/merge`, `/git/squash`, `/git/combine`, `/git/operations/cancel`, `/git/operations/output` |
| Recording | `/recording/pause`, `/recording/resume`, `/recording/poll`, `/worktrees/activate` |

All mutating requests go through `guardRequests`:

- The `Host` header must be a loopback address or `localhost`.
- A mutating request with an `Origin` header must be same-origin.
- A request with a body must use `Content-Type: application/json`.

Timeline and revert paths are resolved against the durable history registry
(`recorderForPath`). The API cannot read an arbitrary Git repository by path.

The embedded PWA is served from the same origin. Unknown paths without a file extension fall back to
`index.html`, so client-side routes survive a reload. Hashed assets are cached immutably; HTML and
other files are not cached.

---

## Frontend

The UI lives in `web/` and is built into `internal/web/dist` with `go:embed`.

- Svelte 5 runes hold one `Status` object as the application state.
- `EventStream` owns the only SSE connection, with exponential backoff, jitter, a heartbeat watchdog,
  and a `wake()` path for focus, visibility, and online events.
- The router maps URLs to views. Timeline selections, file filters, Git tabs, commit comparisons,
  focused branches, and combine selections are all URL state, so reload, back/forward, and shared
  links work.
- Background reloads (refresh, fetch completion, a new timeline snapshot) keep the rendered content
  and scroll position until the replacement arrives. Loading placeholders appear only when a view
  has no content yet; a changed selection may reset the diff scroll to the top.
- Commit message drafts are kept in `localStorage`, keyed by worktree and branch, so leaving the
  Changes tab for another view or worktree, or reloading the PWA, does not discard a message.
  A successful commit, or clearing the text, removes the draft.
- Only one UI window is active. A second window announces itself over `BroadcastChannel`, focuses the
  existing window, and closes itself when the browser allows it.
- The installed PWA uses the Window Controls Overlay; a browser tab keeps the normal topbar.
- The UI uses the shared Tool Roll component library and design tokens
  (`tool-roll/style.css`; Inter and Fira Code come from Tool Roll's bundled `@fontsource`
  dependencies); `AppLayout` is the application shell (no sidebar; brand
  and connection status in the topbar, built-in Settings and theme actions, framed scroll surface
  and scroll-to-top FAB), and dialogs, controls, status chips/lamps, cards and alerts come from
  Tool Roll while app-specific composites adapt its tokens and icons. The Settings dialog exposes
  the theme selector and runtime summary. Read-only diff, patch and output regions are selectable
  via `.tr-selectable` (ADR 0008).

The main views are the overview (status, roots, worktree setup, projects), the timeline drawer, the
Git drawer (Changes, History, Branches), and the branch comparison drawer. The Changes tab is the
working surface for one worktree: it commits the index and offers the checked-out branch's pull,
publish/push and forge pull-request actions without a detour through the Branches tab.

---

## Persistence

| Path | Content |
| --- | --- |
| `~/.config/tachograph/config.yaml` | User configuration. Created on first run. |
| `$XDG_DATA_HOME/tachograph/history/<project>/repo` | History repository, shared object store. |
| `$XDG_DATA_HOME/tachograph/history/<project>/worktrees/<worktree>` | Linked-worktree placeholder; only `.git`. |
| `$XDG_DATA_HOME/tachograph/history/<project>/labels.json` | Snapshot labels, keyed by full commit hash. |
| `$XDG_DATA_HOME/tachograph/git/<project-id>-graph-v1.json` | Cached project commit graph. |
| `$XDG_STATE_HOME/tachograph/activity.json` | Last-active timestamps and cumulative diffstats per worktree. |

`history.root` and `--data-dir` can move the history tree. The graph cache is optional and is rebuilt
when missing or invalid.

---

## Concurrency and safety

| Mechanism | Scope | Purpose |
| --- | --- | --- |
| Repository mutex | One project history repository | Serializes snapshots, worktree removal, label writes, and compaction. |
| `snapshotgate.Gate` | One worktree | Snapshots take the read lock; mutating Git operations take the write lock. |
| `gitflow.Manager` | One project | Allows one mutating Git operation at a time and publishes its state. |
| Recorder worker pool | All worktrees | Four snapshots run concurrently; each worktree has at most one active snapshot. |
| Request guard | HTTP API | Rejects a Host header that is neither loopback nor `localhost`, cross-origin writes, and non-JSON bodies. |

The operation manager and the recorder share the same gate. A snapshot therefore never observes a
half-finished index, checkout, pull, or squash. Fetch and push only move refs and remain ungated.

---

## Failure handling and limits

- Watcher processes restart with exponential backoff from one second to one minute. A process that
  ran for at least 30 seconds resets the backoff.
- A failed snapshot backs off for 30 seconds. `ErrWorktreeBusy` retries after one second instead.
- Snapshot work has a 30-second timeout; the Git engine defaults to two minutes; the source status
  check uses five seconds.
- Rendered patches are capped at 256 KiB and 500 files. Git operation output is bounded by
  `git.outputPreviewLimit` (16 KiB) in the status document and the SSE stream, while the full output
  up to `git.outputLimit` (256 KiB) is served only through `GET /api/v1/git/operations/output`.
  Credentials in URLs are redacted in both.
- Scan errors are collected per root and repository, logged, and exposed as `scanError`; one broken
  path does not hide the rest.
- The UI reconnects SSE with backoff and rebuilds a half-open connection when no heartbeat or data
  arrives for 60 seconds.

---

## Quality gates

`task check` is the definition of done: the Go format check, `go vet`, `go test ./...` and
`task web:check` (Svelte and TypeScript types). The PWA has no unit-test suite yet; a behavior that
belongs to the frontend is verified by the type check and by the Go API tests that back it.

| Gate | Command | What it proves |
| --- | --- | --- |
| Format | `task format:check` | Every Go file is `gofmt`-clean (`task format` rewrites) |
| Vet | `go vet ./...` | Standard-analysis findings |
| Tests | `go test ./...` | Discovery, history, recorder, Git flow, diff rendering and the API |
| Web check | `task web:check` | Svelte and TypeScript types |
| Supply chain | `task audit` | CycloneDX SBOM (syft), vulnerabilities (grype), licenses (grant) |

`task audit` fails on high and critical vulnerabilities (`.grype.yaml`) and on a license outside
`.grant.yaml`. The tool versions are pinned in `mise.toml`; `mise install` provisions them.
`task hooks` installs the lefthook hooks: pre-commit formats and vets Go files, type-checks the web
app and audits a changed `go.mod`/`go.sum`; pre-push runs `task check`.

Releases are cut from `main` with the `release` skill; the version is stamped into
`internal/version` at build time. Nothing is committed and no tag is moved by the release.

## Related documentation

- [Recording and history](recording.md) — snapshots, initialization, timeline, revert, retention.
- [Git integration](git-integration.md) — exact CLI invocations, validation, and safety.
- [Product plan](plans/tachograph.md) — milestones and product direction.
- [ADR 0001](adr/0001-immutable-initialization-prefix.md) — the immutable initialization prefix.
- [ADR 0002](adr/0002-git-workflow-safety.md) — the Git workflow safety boundaries.
- [ADR 0003](adr/0003-the-app-inherits-the-login-shell-path.md) — the login-shell PATH.
- [AGENTS.md](../AGENTS.md) — orientation, non-goals and the working agreements.
