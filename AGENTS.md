# Tachograph

A local history recorder for every Git worktree. Tachograph watches the working directories below
its roots, turns the states between commits into snapshots in a **separate** Git history store, and
gives every worktree its own timeline — without adding a snapshot branch to the project's Git graph.

It is a **Wails3 desktop application**: one CGO-free Go binary embeds the Svelte frontend in a
frameless native window and lives in the system tray. There is no cloud, no telemetry and no
background network operation.

The architecture follows from one constraint: **the project's Git history must stay untouched.**
Every subsystem either feeds the recorder or reads its data; the recorder owns its own repository
per project.

## The documentation map

| Document | Owns |
| --- | --- |
| **`AGENTS.md`** (this file) | orientation: positioning, non-goals, house rules, the stack, the structure, working agreements |
| **`README.md`** | the short overview, installation, quick start and the user-facing capabilities |
| **`docs/README.md`** | the documentation index, reading paths and conventions |
| **`docs/architecture.md`** | principles, process model, discovery, Wails status events, control API, frontend, persistence, concurrency, failure handling, quality gates |
| **`docs/recording.md`** | snapshot contents, history store layout, initialization, triggers, timeline, revert, labels, retention |
| **`docs/git-integration.md`** | project and history repositories, exact Git commands, ref and path validation, diff rendering, locking, credentials |
| **`docs/adr/`** | the decisions behind the rules, with their consequences |
| **`docs/plans/tachograph.md`** | product direction and milestones |
| **`docs/plans/`** (dated) | one implementation plan per feature |

The rule: **a decision changes the document that owns it, before the code.** If a fact appears in
two places, one of them is wrong. Behavior belongs in `docs/`; orientation and agreements belong
here; the rationale for a rule belongs in an ADR.

## Current state

The current release is `v2.3.0`, with the following feature set:

- **Recording.** Every worktree gets a timeline of snapshots. `watchexec` triggers on change when it
  is installed; an adaptive poll is the fallback and the liveness check. A linked worktree that
  appears anywhere is registered within seconds; a removed one is cleaned up.
- **Timeline.** File filter, colored per-file diff, snapshot revert and snapshot labels. Old
  snapshots are thinned and objects reclaimed by compaction.
- **Git workflow.** Changes, file-level staging, commits, a commit graph, branch comparison,
  fetch/pull/push, squash merge and tip-commit combine — one mutating operation at a time, with its
  output permanently visible.
- **Discovery.** Roots, worktree patterns, existing history stores as the durable registry, and
  lifecycle actions (copy patterns and a setup step) for new worktrees.
- **Desktop shell.** Tray supervisor with a supervised Wails3 GUI child process, autostart, `tachograph open`, `tachograph status`, `tachograph shell`, and the native Wails updater matching Steward.
- **Delivery.** Release artifacts are built from `main` with the packaging tasks: Linux binaries
  (`tachograph-linux-amd64`, `tachograph-linux-arm64`), Windows executables
  (`tachograph-windows-amd64.exe`, `tachograph-windows-arm64.exe`), a macOS bundle zip
  (`tachograph-darwin-universal.zip` with `Tachograph.app`) and `SHA256SUMS`, uploaded from `bin/`
  to the GitHub release for `v<VERSION>`.

Tests are Go only; Go changes pass gofumpt, golangci-lint and `go vet`, and the Wails frontend is linted and type-checked (`frontend:lint`, also run by `web:check`, with svelte-check failing on warnings). The frontend has no Vitest suite yet.

## Positioning

- Studio slogan: "Computer Science as Industrial Craftsmanship".
- Public one-liner (studio-page): `Local history recorder for every worktree`
- Classification: **a local recorder for the states between commits — not an IDE plugin, not a
  replacement for Git or `jj`, and not a backup tool.** It records, it does not rewrite the project's
  history.
- Studio state: `available`.
- Studio artifacts:
    - Entry: `../../studio-page/src/data/projects.ts` (`id: 'tachograph'`)
    - Pictogram source: `../../studio-page/design/pictograms/tachograph.svg`
    - Rendered asset: studio-page `src/assets/tachograph0x7f2a.jpeg`
- The studio-page description is updated in a separate, later step.

## Non-goals

- No cloud, sync or telemetry.
- No IDE integration; Tachograph is its own UI.
- No replacement for `git` or `jj`.
- No snapshot branch in the project repository.
- No arbitrary CI/CD; lifecycle actions are local worktree setup only.
- No secrets in the history store.
- No background fetch, pull or push: every network operation is an explicit user or CLI action.
- No force-push, remote branch deletion or automatic history rewrite.
- No automatic conflict resolution, rebase, cherry-pick, revert, checkout, switch, stash or clean.
- No hunk-level staging in the project workflow; staging is file-level.

## House rules

- **Local first.** The control API binds `127.0.0.1` only. The Wails GUI child talks to the tray supervisor exclusively over its stdio pipes (newline-delimited JSON requests, responses, commands and status frames), while the loopback API remains for headless/CLI control. There is no cloud and no telemetry; network access is limited to explicit Git actions and the six-hour GitHub release check (plus user-triggered update downloads) while `checkForUpdates` is enabled.
- **The project's Git history stays untouched.** Snapshots live in a dedicated history repository;
  the project's branches, index and reflog are never used for recording.
- **Orchestrate, do not reimplement.** Git, `watchexec`, `delta` and `difftastic` are invoked as
  external tools. Tachograph keeps their behavior instead of approximating it.
- **One coordinator.** A single process owns discovery, scheduling, writes and status. The UI is a
  client of that process, not a second source of truth.
- **Full snapshots over deltas.** Every status event is a complete status document and every snapshot
  is a complete tree. A slow client never needs a replay.
- **CGO off.** `CGO_ENABLED=0` with the Wails `purego,nofakecgo` tags, set explicitly in the Taskfile.
- **Never force, never rewrite.** No `--force` push, no remote branch deletion, no automatic history
  rewrite, no silent operation on a half-finished Git state.
- **No silent loss.** Snapshot errors and scan errors are logged and exposed; one broken root does
  not hide the rest; credentials are redacted from operation output.
- **English**, including code comments, docs and commit messages. American English. Conventional
  Commits.
- **Quality gate.** `task check` (gofumpt check, golangci-lint, vet, Go tests, web lint) before
  calling a change done; `task audit` for the supply chain.

## Stack (locked)

| Building block | Choice | Rationale |
| --- | --- | --- |
| Language | Go 1.27 minimum (toolchain pinned 1.27.5 via `mise.toml`) | House standard |
| Module | `github.com/TheFranconianCoder/tachograph` | Repo remote |
| License | MPL-2.0 | see `LICENSE` |
| Desktop | Wails3 (studio fork `github.com/TheFranconianCoder/wails/v3` pinned via `go.mod` replace, lazy purego backend) | native window, tray, bindings and events |
| Transport | Wails `Invoke` binding over supervisor stdio RPC + `tachograph:status` event; loopback `net/http` only for headless/CLI | typed desktop IPC, no browser UI |
| UI | Svelte 5 + Vite + TypeScript + Tool Roll → `internal/web/dist` → `go:embed` | one binary; shared studio design system |
| Desktop shell | Tray supervisor (`gogpu/systray`) + supervised Wails3 GUI child over stdio RPC | native window and tray on Win/macOS/Linux |
| Updates | Native Wails updater with the GitHub Releases provider; checks every 6 hours, state in `$XDG_STATE_HOME/tachograph/updates.json` | self-update matching Steward |
| CLI and TUI | Cobra subcommands in the same binary; `bubbletea` for the worktree picker | one binary, no second language |
| Config | YAML (`~/.config/tachograph/config.yaml`) + `config.example.yaml` | visible, editable, documented |
| Snapshot store | a separate Git repository per project, one linked worktree per recorded worktree | Git does the storage; no new format |
| Change detection | `watchexec` (primary) + adaptive polling (fallback) | event-driven, with a safe floor |
| Diff rendering | `delta`, `difftastic` or `git diff` | preserve the tool, do not approximate it |
| IDs | SHA-1 over the absolute path, first 12 hex characters | the path is the identity |
| Events | Wails event `tachograph:status`, complete status per frame | no deltas, no replay |
| Task runner | `Taskfile.yml` + `mise.toml` (+ `lefthook.yml`) | House standard |
| Lint and format | `gofumpt` + `golangci-lint` + `svelte-check` | house quality gate |
| Supply chain | `syft` + `grype` + `grant` (`task audit`) | SBOM, CVEs, licenses |
| Tests | `go test -tags "production,purego,nofakecgo" ./...`; the frontend is type-checked | fast, no browser harness |

**Deliberate non-choices:** any CGO dependency, a browser/PWA UI, a database, an embedded language
runtime, a cloud service, and a snapshot format of our own. Git is the store; Wails3 is the UI.

## Structure

```text
cmd/tachograph/         process entry point and CLI
internal/app/           composition root, tray supervisor, Wails GUI child, headless control API, background loops
internal/desktop/       GUI child supervision, stdio events, reopen handling and Linux desktop entry
internal/updater/       GitHub release checks, cached update state and Wails updater adapter
internal/discovery/     find repositories and worktrees
internal/history/       Git-backed snapshot store and timeline
internal/recorder/      per-worktree snapshot schedule
internal/watcher/       watchexec processes, one per project
internal/snapshotgate/  snapshot/read versus Git-write locks
internal/gitflow/       project Git workflow through the Git CLI
internal/diffview/      the single diff renderer for the timeline, change list and graph
internal/difft/         resolve and invoke delta, difftastic or git diff
internal/gitcmd/        Git command execution and output capture
internal/lifecycle/     worktree setup actions
internal/autostart/     login entry
internal/shell/         the worktree shell
internal/shellenv/      the login-shell environment (ADR 0003)
internal/testutil/       the Git-isolating test environment (ADR 0004)
internal/tui/           the worktree picker
internal/version/       build-stamped version, commit and date
internal/web/           go:embed of the built frontend assets
web/                    Svelte 5 + Vite + TypeScript + Tool Roll
build/                  Wails dev config, packaging metadata, icons and platform manifests
docs/                   behavior, architecture, ADRs, plans
```

`internal/app` wires the components; the feature packages do not import each other's concrete
state except through the coordinator. The UI never holds a second copy of the status document.

## Commands

```bash
task check          # gofumpt check, golangci-lint, vet, Go tests, web type check
task format         # format Go code with gofumpt
task lint           # run golangci-lint
task test               # Go tests
task frontend           # generate bindings + build Svelte frontend into internal/web/dist
task build              # generate bindings, build frontend, build bin/tachograph
task build:windows      # bin/tachograph-windows-<arch>.exe with embedded icon + manifest
task package:linux      # bin/tachograph-linux-<arch>
task package:macos:zip  # bin/Tachograph.app + bin/tachograph-darwin-<arch>.zip
task release:checksums  # bin/SHA256SUMS for the release artifacts in bin/
task dev                # Wails dev mode with hot reload
task run                # build and run bin/tachograph --foreground
task run:headless       # control service only, no desktop window
task audit              # SBOM, vulnerability and license scan
task hooks              # install the lefthook Git hooks
```

## Working agreements

- **The docs are part of the change.** A new Wails binding, config knob, operating rule or safety
  boundary is documented in the document that owns it in the same change.
- **All repository artifacts are written in English**, including code comments, docs and commit
  messages.
- **Do not commit on your own initiative.** Commits are made by the user; a requested commit message
  follows Conventional Commits, present tense, no Markdown, subject within 72 characters.
- **A decision that is not obvious gets an ADR.** Record the context, the decision and its
  consequences in `docs/adr/NNNN-<slug>.md`; the next reader re-judges the rule from it.
- **Plans are dated and temporary.** Implementation plans live in
  `docs/plans/YYYY-MM-DD-<slug>.md`, are checked off while the work proceeds, and are deleted when
  the work lands; lasting decisions move to an ADR. The product plan stays.
- **Releases are built from `main` with the packaging tasks** (`task package:linux`,
  `task build:windows`, `task package:macos:zip`, `task release:checksums`) and uploaded from
  `bin/` to the GitHub release for `v<VERSION>`. The `.opencode/skills/wails-release/` skill walks
  through the full release flow. The binary version is stamped at build time through
  `internal/version` (`-ldflags`); never hand-edit a version constant.
- **Run `task check` before calling work done.** The lefthook pre-push hook runs the same gate.
- **A test that starts Git uses `internal/testutil.GitEnv`**, directly or through `TestMain`, and
  never inherits the developer's signing, editor or hooks (ADR 0004). A fixture that creates a tag
  passes `--no-sign`.
- **The desktop frontend uses Wails3 and Tool Roll** (release builds pin `github:TheFranconianCoder/tool-roll#v0.7.0`; Vite `serve` aliases the sibling `../../tool-roll` checkout for local development, `web/src/main.ts`, ADR 0008). `AppLayout` is
  the application shell (no sidebar; brand in topbar, framed main surface, scroll-to-top),
  and its components and `--tr-*` tokens replace a local palette, modal, select or icon set.
  Tool Roll is the base library; Tachograph-specific spacing and focus-ring geometry live in
  `web/src/app.css` and never prompt edits to Tool Roll. Tool Roll scopes its button styles to its
  own `<button>` components, so external anchors that reuse `tr-btn`/`tr-icon-btn` classes rely on
  the matching `a.tr-btn`/`a.tr-icon-btn` rules in `web/src/app.css`. Read-only diff, patch and output regions
  opt into selection with `.tr-selectable`. Custom full-screen drawers (`GitDrawer`,
  `TimelineDrawer`, `BranchCompareDrawer`) start below `--tr-window-chrome-height` and expose
  `role="dialog"` with `aria-modal="true"` so the Wails titlebar stays draggable and Tool Roll
  disables the topbar actions while they are open.
- **A local `AGENTS.md` is allowed** in a package that uncovers non-obvious behavior worth
  preserving; it must not restate this file.

## Gotchas

- **Updates are checked by the tray supervisor and installed by the GUI process.** The tray owns
  the six-hour check loop and cached state; the GUI initializes Wails' updater with the GitHub
  provider and handles `/api/v1/update/install` locally. A successful install writes
  `$XDG_STATE_HOME/tachograph/reopen-gui-after-update`, emits `updater-restarting`, waits for the
  tray to close IPC and exit, and the relaunched tray consumes the marker to reopen the GUI.
- **Git mutations are background project operations.** `gitflow.Manager` runs one mutating
  operation per project in a goroutine while other projects remain usable; the project list shows a
  running chip and the Git drawer shows a running banner. Mutation dialogs close after the request
  is accepted instead of waiting for terminal output; the UI reacts to completed operations from
  status frames and shows completion or failure as a toast. Do not introduce dialog-local wait
  loops or a global Git busy flag.
- **Git hooks inherit the target worktree.** `gitflow` runs every Git command with `Dir` and `PWD`
  set to the target worktree, so hooks and `mise x` inside a hook read that worktree's
  `mise.toml` settings. Keep both aligned when changing how Git processes are started.
- **Only the maximized flag is persisted.** The GUI child stores `window.json` in
  `$XDG_STATE_HOME/tachograph` as `{ "maximized": bool }`, restores it via Wails `StartState`, and
  writes only on actual maximize, unmaximize or restore transitions. Unchanged restored state is
  not rewritten; window size, position, minimize and fullscreen are ignored.
- **The app takes its PATH from the login shell.** Started from a launcher or autostart, the
  session PATH lacks mise shims and `~/.local/bin`, so Git hooks (`lefthook` → `task` → `go`/`pnpm`)
  and optional tools are not found. The app resolves the login shell once at startup
  ([ADR 0003](docs/adr/0003-the-app-inherits-the-login-shell-path.md)); `TACHOGRAPH_SHELL_ENV=0`
  disables it.
- **The worktree path is the identity.** Moving a worktree changes its path hash and starts a new
  history store. That is deliberate.
- `watchexec` is optional: `watcher.engine: auto` uses it when installed and polls otherwise.
  `watchexec` mode makes the app refuse to start without it.
- `delta` and `difftastic` are optional; without them the timeline shows Git's unified diff.
  Patches are capped at 256 KiB and 500 files.
- Fetch and push move refs and are **not** gated by the snapshot gate; everything that mutates the
  worktree takes the write lock, so a snapshot never observes a half-finished index, checkout or
  squash.
- Snapshot work has a 30-second timeout; a failed snapshot backs off for 30 seconds and a busy
  worktree retries after one second.
- The history repository stores linked-worktree placeholders that contain only `.git`; the real
  files stay in the project worktree.
