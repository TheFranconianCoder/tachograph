# Architecture

Tachograph is a single, CGO-free Wails3 desktop binary with a tray-resident recorder and an embedded
Svelte frontend. The tray supervisor runs recording, the tray and the loopback control API; the
Wails window runs as a supervised child process, talks to the supervisor over its stdio pipes and
receives `tachograph:status` events. It records the states between Git commits for every worktree
without writing snapshot branches into the project repository.

The architecture follows from one constraint: the project's Git history must stay untouched.
Tachograph therefore keeps a separate Git repository per project for the recorder, and every other
subsystem either feeds that recorder or reads its data. The exact process split and wire protocols are described in
[Process model and communication](process-model.md).

```text
cmd/tachograph
└── internal/app                 composition root, tray supervisor, Wails GUI child, control API, loops
    ├── desktop                 GUI child supervision, desktop entry and application identity
    ├── discovery                find repositories and worktrees
    ├── history                  Git-backed snapshot store and timeline
    ├── recorder                 per-worktree snapshot schedule
    ├── watcher                  watchexec processes, one per project
    ├── snapshotgate             snapshot/read vs. Git-write locks
    ├── gitflow                  project Git workflow through the Git CLI
    ├── diffview / difft         delta, difftastic, or git diff
    └── web                      embedded frontend assets
```

---

## Design principles

- **Local first.** The control API binds `127.0.0.1` only and serves headless/CLI clients. The
  Wails GUI child never connects to it: API requests and responses, commands and status frames
  travel over the child's stdin/stdout pipes. There is no cloud, no telemetry, and no background
  network operation.
- **Separate storage.** Snapshots live in a dedicated history repository. The project's branches,
  index, and reflog are never used for recording.
- **External tools.** Git, `watchexec`, `delta`, and `difftastic` are invoked as external tools.
  Tachograph keeps their behavior instead of approximating it.
- **One coordinator.** A single process handles discovery, scheduling, writes, and status. The UI
  is a client of that process and does not keep a second copy of the state.
- **Complete snapshots.** Every Wails status event is a complete status document, and every
  snapshot is a complete tree. A slow client never needs a replay.

---

## Process model

`internal/app.RunTray` starts the tray supervisor: it manages the tray icon (`gogpu/systray`), the
recorder, the loopback control listener and a fixed set of background loops. The Wails GUI is a
separate child process started with `--gui` by `internal/desktop.GUIProcess`; it is launched on
demand and exits when its window closes. `internal/app.App.Run` starts only the headless control
service for `--headless` or socket use.

| Loop | Cadence | Responsibility |
| --- | --- | --- |
| `scanLoop` | every 2 minutes, plus once at startup | Discover projects and worktrees, ensure history stores, apply lifecycle actions, refresh status. |
| `worktreeWatchLoop` | every 2 seconds | Detect changes below each project's `<common-dir>/worktrees` directory and trigger a debounced rescan. |
| `supervisor.Run` | event driven | Snapshot the worktrees whose scheduled poll is due, or that received a watcher trigger. |
| `dirtyLoop` | every 10 seconds while a desktop status consumer is connected | Run `git status` and read operation markers for the source checkout. |
| `hibernateLoop` | every 15 seconds or faster | Stop watcher processes for projects that have been quiet longer than `watcher.hibernateAfterMs`. |
| `flushActivityLoop` | every 15 seconds | Persist the last-active map and the newest cumulative diffstats per worktree. |
| `compactionLoop` | at most one minute after startup, then every `history.compaction.interval` | Thin old snapshots and reclaim objects. |
| update loop | at start, then every 6 hours (configurable via `checkForUpdates`) | Check GitHub Releases, cache the update state and mark the tray when an update is available. |

The `gogpu/systray` tray and the per-user IPC socket live in the supervisor process. Closing the
desktop window ends the GUI child process; the recorder and control service continue in the
supervisor, and opening the tray again starts a fresh GUI child process. A later launch talks to the
running tray over the IPC socket to open or focus the GUI. Started from an interactive terminal on
Linux, the tray supervisor detaches into its own session and logs to
`$XDG_STATE_HOME/tachograph/tachograph.log` unless `--foreground` is passed. `SIGINT`/`SIGTERM` and
tray Quit stop the child, remove the tray and shut the supervisor down.

`task dev` is the deliberate development exception, matching Steward's direct `--gui` entry point:
the Wails GUI runs as the primary process with an in-process `App` backend and no tray, IPC socket,
desktop entry or separate GUI child. Its loopback service listens on port `19211` for CLI checks,
and the backend is invoked in-process through `WailsService`; production keeps the tray supervisor
and stdio GUI child split.

### Startup sequence

1. `app.New` adopts the login shell's `PATH` (ADR 0003) and then loads the config, resolves the
   history root, the diff renderer, the Git engine, and the watcher binary. The adopt step is what
   lets a launcher-started app run Git hooks and find mise-managed tools.
2. It creates the snapshot gate, the recorder supervisor, and the Git operation manager.
3. `RunTray` / `Run` writes a default config when none exists, reconciles the autostart entry
   (except in the standalone development GUI), and binds `127.0.0.1:<server.port>` for the control
   API. The desktop path first takes the per-user IPC endpoint; a later launch asks the running
   tray to open or focus the GUI.
4. The control server and all background loops start; `RunTray` installs the Linux XDG desktop
   entry/icon when needed and creates the system tray.
5. `RunTray` opens the Wails GUI child unless `--no-open` is set or `ui.open` is false, or when the
   reopen marker from a completed self-update is present. The child runs `RunGUIProcess`, serving
   the embedded frontend, binding `WailsService` to the supervisor's stdio RPC transport and
   initializing Wails' native updater with the GitHub Releases provider. The supervisor handles
   each request against the same in-process API handler used by the loopback listener; no HTTP
   connection is involved.
6. The GUI shows a small loading state until its first status request succeeds; a failed request
   shows a short error card with Retry.
7. `task dev` / `wails3 dev` runs the Wails GUI directly with an in-process backend on port
   `19211`; it skips the tray, IPC endpoint, desktop entry, autostart changes and terminal detach.
   The GUI waits for `FRONTEND_DEVSERVER_URL` itself before creating the Wails app, then closes the
   embedded app when the window closes so the Wails dev session stops like Steward's.
8. Shutdown stops the GUI child, closes the IPC endpoint, removes the tray, closes the operation
   manager, stops watcher processes, and shuts the control server down with a three-second grace
   period.

---

## Updates and self-update

The tray supervisor runs the update check loop and the JSON state cache at
`$XDG_STATE_HOME/tachograph/updates.json` (Windows: the per-user cache directory). When
`checkForUpdates` is enabled, it looks up the latest Tachograph GitHub release at startup and every
six hours via the GitHub Releases provider, verifies whether the running version has a published
tag, and stores the result including release notes, URL, asset name and any error. The tray menu
shows the check state, offers **Check for updates**, and switches to the orange update icon and an
**Update available** item when a newer release exists. Manual checks are forced and run immediately;
`GET /api/v1/status` carries the cached update state. In the GUI, an available update is marked by
an accent dot on the topbar Settings icon; the release notes and install action live in Settings.

The GUI child initializes all Wails updater wiring from Steward: `updater.HandleHelperMode()` runs
before any application startup, `app.Updater.Init` uses the GitHub Releases provider with checksum
verification against `SHA256SUMS`, macOS maps to `darwin/universal`, and the built-in updater window
is disabled (`WindowNone`). `WailsService` handles `POST /api/v1/update/install` locally in the GUI
process instead of forwarding it to the tray supervisor. On success the service writes the reopen
marker, emits `updater-restarting` over stdout, and asks the Wails updater to spawn its helper
process. The tray supervisor closes the IPC endpoint and waits for the GUI child to exit before
shutting down, so the helper can replace the binary or `Tachograph.app` bundle and relaunch
Tachograph. The relaunched tray consumes `reopen-gui-after-update` and opens the GUI. A failed
restart emits `updater-restart-failed` and the supervisor reopens the IPC endpoint.

---

## Discovery and the durable registry

Discovery has two inputs that overlap in part:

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

Moving a worktree changes its path hash and therefore starts a new history store because the path
is the identity.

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

The desktop UI receives complete status snapshots through the Wails event `tachograph:status`:

- The frontend reads one snapshot through the `WailsService.Invoke` binding on mount and after a
  manual refresh. In the GUI child the binding frames each request as one JSON line on stdout and
  correlates the supervisor's response by request ID from stdin. The supervisor executes the same
  validated API handler in-process and writes the response back to stdin.
- `notifyStatus` updates the tray and coalesces backend changes for 120 ms, so a scan that snapshots
  twenty worktrees produces one event instead of twenty. The supervisor writes each coalesced frame
  as one JSON line to the GUI child's stdin; the child re-emits it as the `tachograph:status` Wails
  event.
- Every event carries the complete current `Status`; the frontend replaces its state instead of
  applying incremental patches.
- The same status document backs `GET /api/v1/status` for the headless/CLI control API.

The frontend replaces its whole state with each frame. There are no partial patches that could drift.

Each `operations[]` entry in the frame carries only a bounded output preview. The Changes commit
feedback and the Branches Git activity strip render at most two lines of it; a per-entry **Details**
button opens a modal that fetches the full captured output from
`GET /api/v1/git/operations/output?id=<operation-id>`. The response includes a `truncated` flag, so a
hook that exceeded the detail limit is marked instead of silently cut
([ADR 0005](adr/0005-operation-output-preview-and-detail.md)). The frontend derives active
operations per project from this list, marks the affected project card and Git drawer while one
runs, disables only that project's mutating Git actions, closes mutation dialogs after the server
accepts the request, and shows terminal success or failure as a toast.

The newest cumulative diffstats per worktree are persisted in
`$XDG_STATE_HOME/tachograph/activity.json` and restored on startup, so the project list shows the
`+/-` numbers immediately after a restart.

`dirtyLoop` refreshes the working checkout rather than the snapshot store. It runs only while a UI is connected
and uses `git status --porcelain=v2 --branch` plus the presence of `SQUASH_MSG`, `MERGE_HEAD`,
`CHERRY_PICK_HEAD`, and rebase directories.

---

## HTTP API

`internal/app/server.go` registers the API under `/api/v1`. The main groups are:

| Group | Examples |
| --- | --- |
| Service | `/status`, `/health`, `/open`, `/quit` |
| Updates | `/update/check` (GET status via `/status`, `POST` force check, `PUT` automatic check toggle), `/update/install` (GUI-local in the desktop app), `/open-url`, `/ui/open` |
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

The loopback listener serves headless/CLI control commands only. The Wails GUI child never calls
it: its `WailsService.Invoke` requests travel over the child's stdio pipes and are dispatched to the
same API handler inside the tray supervisor. The GUI child never serves web files itself: Wails
serves the embedded `internal/web` assets to the webview. No public static web UI or PWA manifest is
served.

---

## Frontend

The UI lives in `web/` and is built into `internal/web/dist` with `go:embed`; Wails serves it as the
desktop window assets and exposes generated bindings in `web/bindings`.

- Svelte 5 runes hold one `Status` object as the application state.
- The Wails `tachograph:status` event delivers complete status snapshots; API actions use the
  generated `WailsService.Invoke` binding.
- The router maps URLs to views. Timeline selections, file filters, Git tabs, commit comparisons,
  focused branches, and combine selections are all URL state, so reload, back/forward, and shared
  links work.
- Background reloads (refresh, fetch completion, a new timeline snapshot) keep the rendered content
  and scroll position until the replacement arrives. Loading placeholders appear only when a view
  has no content yet; a changed selection may reset the diff scroll to the top.
- Commit message drafts are kept in `localStorage`, keyed by worktree and branch, so leaving the
  Changes tab for another view or worktree, or reloading the frontend, does not discard a message.
  A successful commit, or clearing the text, removes the draft.
- The single Wails window is frameless and uses Tool Roll's native window controls. Closing it ends
  the GUI child process; the tray supervisor remains running, and reopening it creates a new child.
- The UI uses the shared Tool Roll component library and design tokens
  (`tool-roll/style.css`; Inter and Fira Code come from Tool Roll's bundled `@fontsource`
  dependencies); `AppLayout` is the application shell (no sidebar; brand and built-in Settings and
  theme actions in the topbar, with an accent dot on Settings while an update is available, framed
  scroll area and scroll-to-top FAB), and dialogs, controls, status chips/lamps, cards and alerts
  come from Tool Roll while app-specific composites adapt its tokens and icons. The Settings dialog exposes
  the theme selector and runtime summary. Read-only diff, patch and output regions are selectable
  via `.tr-selectable` (ADR 0008).

The main views are the overview (status, roots, worktree setup, projects), the timeline drawer, the
Git drawer (Changes, History, Branches), and the branch comparison drawer. The Changes tab is the
working view for one worktree: it commits the index and offers the checked-out branch's pull,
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
| `$XDG_STATE_HOME/tachograph/tachograph.log` | Tray supervisor log when detached from an interactive terminal. |
| `$XDG_STATE_HOME/tachograph/window.json` | Whether the GUI window was maximized (`{ "maximized": bool }`). |

`history.root` and `--data-dir` can move the history tree. The graph cache is optional and is rebuilt
when missing or invalid. `window.json` stores only the maximized flag. The GUI restores it through
Wails' `StartState` on startup and updates it on `WindowMaximise`, `WindowUnMaximise` and
`WindowRestore` events; window size, position, minimize and fullscreen are not stored.

---

## Concurrency and safety

| Mechanism | Scope | Purpose |
| --- | --- | --- |
| Repository mutex | One project history repository | Serializes snapshots, worktree removal, label writes, and compaction. |
| `snapshotgate.Gate` | One worktree | Snapshots take the read lock; mutating Git operations take the write lock. |
| `gitflow.Manager` | One project | Runs one mutating Git operation at a time in the background and publishes its state. |
| Recorder worker pool | All worktrees | Four snapshots run concurrently; each worktree has at most one active snapshot. |
| Request guard | HTTP API | Rejects a Host header that is neither loopback nor `localhost`, cross-origin writes, and non-JSON bodies. |

The operation manager and the recorder share the same gate. A snapshot therefore never observes a
half-finished index, checkout, pull, or squash. Fetch and push only move refs and remain ungated.
Different projects can run operations at the same time; within one project a second mutation is
rejected with `another Git operation is running`.

---

## Failure handling and limits

- Watcher processes restart with exponential backoff from one second to one minute. A process that
  ran for at least 30 seconds resets the backoff.
- A failed snapshot backs off for 30 seconds. `ErrWorktreeBusy` retries after one second instead.
- Snapshot work has a 30-second timeout; the Git engine defaults to two minutes; the source status
  check uses five seconds.
- Rendered patches are capped at 256 KiB and 500 files. Git operation output is bounded by
  `git.outputPreviewLimit` (16 KiB) in the status document and status events, while the full output
  up to `git.outputLimit` (256 KiB) is served only through `GET /api/v1/git/operations/output`.
  Credentials in URLs are redacted in both.
- Scan errors are collected per root and repository, logged, and exposed as `scanError`; one broken
  path does not hide the rest.
- The Wails frontend receives status updates through its event bridge and refreshes the status document on demand.

---

## Quality gates

`task check` is the definition of done: the `gofumpt` format check, `golangci-lint`, `go vet`,
`go test` with the Wails purego tags and `task web:check` (Svelte and TypeScript types, including
Wails bindings). The frontend has no unit-test suite yet; a behavior that belongs to the frontend is
verified by the type check and by the Go tests that back it.

| Gate | Command | What it proves |
| --- | --- | --- |
| Format | `task format:check` | Every Go file is `gofumpt`-clean (`task format` rewrites) |
| Lint | `task lint:go` | `golangci-lint` (`.golangci.yml`) with the Wails purego build tags |
| Vet | `go vet -tags "production,purego,nofakecgo" ./...` | Standard-analysis findings |
| Tests | `task test:go` | Discovery, history, recorder, Git flow, diff rendering and the API |
| Web check | `task web:check` | Svelte and TypeScript types |
| Supply chain | `task audit` | CycloneDX SBOM (syft), vulnerabilities (grype), licenses (grant) |

`task audit` fails on high and critical vulnerabilities (`.grype.yaml`) and on a license outside
`.grant.yaml`. The tool versions are pinned in `mise.toml`; `mise install` provisions them.
`task hooks` installs the lefthook hooks: pre-commit formats, lints and vets Go files, type-checks
the web app and audits a changed `go.mod`/`go.sum`; pre-push runs `task check`.

Release artifacts are built from `main` with `task package:linux`, `task build:windows`,
`task package:macos:zip` and `task release:checksums`; the version is stamped into
`internal/version` at build time. The files in `bin/` are uploaded to the GitHub release for
`v<VERSION>`; nothing is committed and no tag is moved by the build tasks.

## Related documentation

- [Recording and history](recording.md): snapshots, initialization, timeline, revert, retention.
- [Git integration](git-integration.md): exact CLI invocations, validation, and safety rules.
- [Product plan](plans/tachograph.md): milestones and product direction.
- [ADR 0001](adr/0001-immutable-initialization-prefix.md): the immutable initialization prefix.
- [ADR 0002](adr/0002-git-workflow-safety.md): the Git workflow safety rules.
- [ADR 0003](adr/0003-the-app-inherits-the-login-shell-path.md): the login-shell PATH.
- [AGENTS.md](../AGENTS.md): orientation, non-goals and the working agreements.
