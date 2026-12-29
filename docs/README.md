# Tachograph documentation

These documents describe how Tachograph works: the Wails3 desktop shell, the Git-backed recorder,
the worktree model, the timeline and Git workflow, and the headless control API. They complement the
[README](../README.md), which is the short overview and quick start, and [AGENTS.md](../AGENTS.md),
which covers orientation and the working agreements.

## Document map

| Document | What it covers |
| --- | --- |
| [Architecture](architecture.md) | Process startup, components, discovery, Wails status events, control API, frontend, persistence, concurrency |
| [Process model and communication](process-model.md) | Tray supervisor and Wails GUI roles, stdio protocol, IPC and loopback channels, development mode |
| [Recording and history](recording.md) | Snapshot contents, history store layout, initialization, triggers, timeline, revert, labels, retention |
| [Git integration](git-integration.md) | Project and history repositories, exact Git commands, ref and path validation, diff rendering, locking, credentials |
| [ADR 0001](adr/0001-immutable-initialization-prefix.md) | Why the initialization prefix is immutable during compaction |
| [ADR 0002](adr/0002-git-workflow-safety.md) | Safety rules for the project Git workflow |
| [ADR 0003](adr/0003-the-app-inherits-the-login-shell-path.md) | Why the app takes its PATH from the login shell |
| [ADR 0004](adr/0004-tests-ignore-the-developers-git-config.md) | Why tests ignore the developer's Git configuration |
| [ADR 0005](adr/0005-operation-output-preview-and-detail.md) | Why operation output is a bounded preview with an on-demand detail |
| [ADR 0006](adr/0006-pull-gates-on-tracked-modifications.md) | Why pull gates on tracked modifications rather than worktree dirtiness |
| [ADR 0007](adr/0007-portier-is-an-optional-runner.md) | Historical: Portier runner (superseded by Wails3 desktop, ADR 0009) |
| [ADR 0008](adr/0008-adopt-tool-roll-as-ui-system.md) | Adopt Tool Roll as the UI design system |
| [ADR 0009](adr/0009-wails3-desktop-shell.md) | Tray supervisor plus supervised Wails3 GUI child process |
| [Product plan](plans/tachograph.md) | Product direction, milestones, and the implemented scope |

## Reading paths

- **New contributor:** start with [Architecture](architecture.md), then read
  [Recording and history](recording.md) and [Git integration](git-integration.md).
- **Working on recording or retention:** read [Recording and history](recording.md) and
  [ADR 0001](adr/0001-immutable-initialization-prefix.md). The history store and the compaction rules
  are intentionally coupled.
- **Working on the Git workflow:** read [Git integration](git-integration.md) and
  [ADR 0002](adr/0002-git-workflow-safety.md). The safety rules are a required part of the design,
  and the implementation must keep them. When touching pull controls, also read
  [ADR 0006](adr/0006-pull-gates-on-tracked-modifications.md): pull gates on `modified`, not on the
  broad `dirty` flag.
- **Working on the API or UI:** read [Architecture](architecture.md) first. It describes the status
  document, Wails events and bindings, stdio RPC, URL-backed views, and the loopback guard.
- **Working on startup, hooks or tool discovery:** read [Architecture](architecture.md) and
  [ADR 0003](adr/0003-the-app-inherits-the-login-shell-path.md). A launcher-started app depends on
  the login-shell PATH for Git hooks and optional tools.

## Conventions

- These documents use American English.
- Behavior descriptions follow the current implementation; planned work stays out of these
  documents.
- Code references point at the files that implement a behavior. When behavior changes, update the
  matching document in the same change.
- **A decision changes its document before the code changes.** Orientation and the working
  agreements live in [AGENTS.md](../AGENTS.md); behavior lives in this directory; rationale lives in
  an ADR under `adr/`.
- Git commands are shown as examples with placeholders such as `<worktree>` and `<hash>`. Tachograph
  always invokes Git with an argument array, never through a shell string.
- "Project repository" means the user's real Git repository. "History repository" means Tachograph's
  separate snapshot store. "Placeholder" means the linked-worktree entry inside the history
  repository that points its `core.worktree` at a real worktree.
- "Snapshot" means one recorded state: a commit on a worktree's `wt/...` branch.
- Configuration uses Go duration strings such as `1500ms`, `10s`, or `1h`. API fields named `*Ms`
  are milliseconds; `uptimeSeconds` is seconds.
