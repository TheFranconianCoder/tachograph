# Tachograph

A local history recorder for every Git worktree. Tachograph watches the working directories below
its roots, turns the states between commits into snapshots in a **separate** Git history store, and
gives every worktree its own timeline — without adding a snapshot branch to the project's Git graph.

It is a **desktop application**: one CGO-free Go binary that serves an embedded Svelte PWA on
loopback and lives in the system tray. There is no cloud, no telemetry and no background network
operation.

The architecture follows from one constraint: **the project's Git history must stay untouched.**
Every subsystem either feeds the recorder or reads its data; the recorder owns its own repository
per project.

## The documentation map

| Document | Owns |
| --- | --- |
| **`AGENTS.md`** (this file) | orientation: positioning, non-goals, house rules, the stack, the structure, working agreements |
| **`README.md`** | the short overview, installation, quick start and the user-facing capabilities |
| **`docs/README.md`** | the documentation index, reading paths and conventions |
| **`docs/architecture.md`** | principles, process model, discovery, status and SSE, HTTP API, frontend, persistence, concurrency, failure handling, quality gates |
| **`docs/recording.md`** | snapshot contents, history store layout, initialization, triggers, timeline, revert, labels, retention |
| **`docs/git-integration.md`** | project and history repositories, exact Git commands, ref and path validation, diff rendering, locking, credentials |
| **`docs/adr/`** | the decisions behind the rules, with their consequences |
| **`docs/plans/tachograph.md`** | product direction and milestones |
| **`docs/plans/`** (dated) | one implementation plan per feature |

The rule: **a decision changes the document that owns it, before the code.** If a fact appears in
two places, one of them is wrong. Behavior belongs in `docs/`; orientation and agreements belong
here; the rationale for a rule belongs in an ADR.

## Current state

The current release is `v1.1.0`, with the following feature set:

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
- **Desktop shell.** Tray and autostart, `tachograph open`, `tachograph status`, `tachograph shell`.
- **Delivery.** Five release binaries (Linux/macOS/Windows) plus `SHA256SUMS`, built from the
  developer machine by the `release` skill.

Tests are Go only; the PWA is linted and type-checked (`web:lint`, also run by `web:check`, with svelte-check failing on warnings) and has no Vitest suite yet.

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

- **Local first.** The server binds `127.0.0.1` only. There is no cloud, no telemetry and no
  background network operation.
- **The project's Git history stays untouched.** Snapshots live in a dedicated history repository;
  the project's branches, index and reflog are never used for recording.
- **Orchestrate, do not reimplement.** Git, `watchexec`, `delta` and `difftastic` are invoked as
  external tools. Tachograph keeps their behavior instead of approximating it.
- **One coordinator.** A single process owns discovery, scheduling, writes and status. The UI is a
  client of that process, not a second source of truth.
- **Full snapshots over deltas.** Every SSE frame is a complete status document and every snapshot
  is a complete tree. A slow or reconnecting client never needs a replay.
- **CGO off.** `CGO_ENABLED=0` end to end, set explicitly in the Taskfile. The tray is pure Go.
- **Never force, never rewrite.** No `--force` push, no remote branch deletion, no automatic history
  rewrite, no silent operation on a half-finished Git state.
- **No silent loss.** Snapshot errors and scan errors are logged and exposed; one broken root does
  not hide the rest; credentials are redacted from operation output.
- **English**, including code comments, docs and commit messages. American English. Conventional
  Commits.
- **Quality gate.** `task check` (format check, vet, Go tests, web lint) before calling a
  change done; `task audit` for the supply chain.

## Stack (locked)

| Building block | Choice | Rationale |
| --- | --- | --- |
| Language | Go 1.26 minimum (toolchain pinned 1.27.3 via `mise.toml`) | House standard |
| Module | `github.com/TheFranconianCoder/tachograph` | Repo remote |
| License | MPL-2.0 | see `LICENSE` |
| HTTP | `net/http` (loopback, embedded) | small surface, no framework |
| UI | Svelte 5 + Vite + TypeScript + Tool Roll → `internal/web/dist` → `go:embed` | one binary, no CORS; shared studio design system |
| Desktop shell | `github.com/gogpu/systray` (pure Go, zero CGO) | tray on Win/macOS/Linux |
| CLI and TUI | Cobra subcommands in the same binary; `bubbletea` for the worktree picker | one binary, no second language |
| Config | YAML (`~/.config/tachograph/config.yaml`) + `config.example.yaml` | visible, editable, documented |
| Snapshot store | a separate Git repository per project, one linked worktree per recorded worktree | Git does the storage; no new format |
| Change detection | `watchexec` (primary) + adaptive polling (fallback) | event-driven, with a safe floor |
| Diff rendering | `delta`, `difftastic` or `git diff` | preserve the tool, do not approximate it |
| IDs | SHA-1 over the absolute path, first 12 hex characters | the path is the identity |
| Events | SSE, one connection, complete status per frame | no deltas, no replay |
| Task runner | `Taskfile.yml` + `mise.toml` (+ `lefthook.yml`) | House standard |
| Supply chain | `syft` + `grype` + `grant` (`task audit`) | SBOM, CVEs, licenses |
| Tests | `go test ./...`; the PWA is type-checked | fast, no browser harness |

**Deliberate non-choices:** any CGO dependency, a native WebView, a database, an embedded language
runtime, a cloud service, and a snapshot format of our own. Git is the store; the PWA is the UI.

## Structure

```text
cmd/tachograph/         process entry point and CLI
internal/app/           composition root, HTTP server, tray, background loops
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
internal/stream/        SSE broadcast hub
internal/version/       build-stamped version, commit and date
internal/web/           go:embed of the built PWA
web/                    Svelte 5 + Vite + TypeScript + Tool Roll
docs/                   behavior, architecture, ADRs, plans
```

`internal/app` wires the components; the feature packages do not import each other's concrete
state except through the coordinator. The UI never holds a second copy of the status document.

## Commands

```bash
task check          # format check, vet, Go tests, web type check
task test           # Go tests
task build          # PWA build + static binary
task run            # tray + local service, opens the UI
task run:headless   # service only, no tray, no browser
task audit          # SBOM, vulnerability and license scan
task hooks          # install the lefthook Git hooks
```

## Working agreements

- **The docs are part of the change.** A new endpoint, config knob, operating rule or safety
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
- **Releases are cut from `main` with the `release` skill** (`.opencode/skills/release/`). The
  binary version is stamped at build time through `internal/version` (`-ldflags`); never hand-edit a
  version constant.
- **Run `task check` before calling work done.** The lefthook pre-push hook runs the same gate.
- **A test that starts Git uses `internal/testutil.GitEnv`**, directly or through `TestMain`, and
  never inherits the developer's signing, editor or hooks (ADR 0004). A fixture that creates a tag
  passes `--no-sign`.
- **The web UI uses Tool Roll** (`tool-roll` package pinned to a GitHub release tag, `web/src/main.ts`, ADR 0008). `AppLayout` is
  the application shell (no sidebar; brand/profile in topbar, framed main surface, scroll-to-top),
  and its components and `--tr-*` tokens replace a local palette, modal, select or icon set.
  Read-only diff, patch and output regions opt into selection with `.tr-selectable`.
- **A local `AGENTS.md` is allowed** in a package that uncovers non-obvious behavior worth
  preserving; it must not restate this file.

## Gotchas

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
