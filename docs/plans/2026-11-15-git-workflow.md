# Tachograph — Git workflow: changes, history graph, review and squash merge

**Status:** ready for implementation (revision 4; decisions confirmed, not started)

**Date:** 2026-11-15

**Scope:** support the workflow around agent-created worktrees: stage and commit progress in the
source worktree, inspect a project graph over all refs including remote branches, compare branches,
fetch/pull/push, and squash-merge a source worktree branch into the main worktree with a custom
commit message.

This is a focused workflow layer, not a general Git client.

---

## 1. Summary

Agent-driven work often looks like this:

1. An agent creates a worktree and edits files there.
2. The user reviews the changes, stages files and commits progress in the source worktree.
3. The user inspects the project graph over all refs, compares the source branch with main or a
   remote branch, then squash-merges the source branch into main with a commit message that
   describes the integrated change.
4. The user fetches, pulls and pushes as needed.

Tachograph already knows every worktree, its branch, its upstream position, its dirty state and its
local history. The plan extends that knowledge into the same daily loop:

- **Changes** — stage files and commit progress in a source worktree, including an agent-friendly
  CLI.
- **History graph** — show a project-level commit graph with all refs, including remote branches.
- **Review** — compare any two branches, including remote-tracking branches, with commits, files and
  a theme-aware patch.
- **Sync** — fetch, pull and push, explicit and safe.
- **Squash merge** — squash a source worktree branch into the main worktree with a custom message,
  without creating a merge commit.

The integration bet is **recovery before mutation**: every pull and squash merge takes a fresh local
snapshot first and labels it as a checkpoint. Tachograph does not commit the user's work
automatically, does not resolve conflicts and does not rewrite history outside an explicitly
confirmed squash abort.

The feature follows the existing principles: local-first, explicit user action, Git CLI as the
engine, no background network access, no force push and no automatic conflict resolution.

---

## 2. Goals and non-goals

### Goals

- Show file-level changes in a worktree; stage and unstage selected files.
- Commit staged changes with a user-provided message.
- Offer the same stage/commit flow from the CLI so agents can use it directly.
- Show a project-level commit graph with all refs; this is a central project function, not a
  per-worktree view.
- Include local and remote-tracking branches in the graph and in branch comparison.
- Compare two branches: ahead/behind counts, unique commits, changed files, per-file and full patch,
  commit drill-down and deep links.
- Fetch, fast-forward pull and push a branch from the UI and the CLI.
- Squash-merge a source worktree branch into the main worktree with a custom commit message.
- Detect squash conflicts, list conflicted paths and support abort. Conflict resolution and continue
  are explicitly outside this task.
- Record every worktree mutation as a checkpoint snapshot and every operation as a visible result.
- Keep the recorder and Git operations from observing each other's half-finished state.
- Keep all existing guarantees: the history store is never pushed and snapshots never rewrite the
  project's history.

### Non-goals (for the first release)

- Hunk-level or line-level staging was deferred for the first release. It is now available through
  an explicit line selection view; whole-file staging remains the default action.
- Amend, interactive rebase, rebase, cherry-pick, revert, reset, checkout or switch as user-facing
  actions.
- A reset UI beyond the internal, explicitly confirmed abort of a pending squash merge.
- Force push, `--force-with-lease`, remote branch deletion or tag management.
- Conflict resolution of any kind: no conflict editor, no stage-as-resolved action, no continue
  action, no guided merge or squash resolution. Tachograph may detect and report a conflict and
  abort a squash; finishing a conflicted operation is a terminal/Git task.
- Background fetch, auto-pull, auto-push or polling remotes. Network access is always an explicit
  user action.
- Regular merge commits or fast-forward merges as worktree integration modes. The first integration
  mode is squash; a diverged pull and every conflict stay terminal tasks.
- GitHub/GitLab/Gitea pull-request integration.
- Review comments, approvals or any other remote collaboration state.
- In-app credential storage or a credential prompt. Authentication stays with the user's Git
  credential helper/SSH agent.
- Replacing `git` for complex workflows; the CLI remains available and the UI links to it where a
  workflow is intentionally out of scope.

---

## 3. User workflows

### 3.1 Commit progress in a source worktree

1. Open a source worktree and switch to **Changes** in the Git drawer.
2. The drawer lists staged, unstaged and untracked files with their status. The filter above the
   list matches a full path or file-name substring and highlights the match in every group.
3. Select files and press **Stage** or **Unstage**. A file diff is available before staging.
4. Enter a commit message and press **Commit**.
5. Tachograph commits only the staged changes, triggers a snapshot and refreshes dirty/ahead state.
6. If a pre-commit hook modifies files or fails, the error is shown and the commit can be retried or
   cancelled. Tachograph never bypasses hooks.

`Stage all` is explicit and includes untracked files. Known secret patterns (`.env`, `*.pem`,
`*.key`, SSH keys, excluding `.env.example`, `*.example` and `*.sample`) are highlighted before
staging; the user still decides.

### 3.2 Inspect the project history graph

1. Open the project's Git drawer and switch to **History**. The graph is a central project function,
   not a per-worktree view.
2. The graph always shows **all refs**: local branches, remote-tracking branches such as
   `origin/main` and `origin/feature/x`, tags and other refs.
3. The graph shows lanes, commit hashes, subjects, authors, times and ref chips.
4. Select a commit to see its files and patch.
5. Open a commit; it becomes the comparison base. Ctrl/Cmd-click one other commit to mark it as
   head. The header shows both hashes and a **Compare** action, which opens `Both` mode for a direct
   diff. The `BASE`/`HEAD` labels are overlays and never change a row height. Both selections are
   stored in the Git URL, so they survive Compare, tab switches and reloads. **Compare from here**
   still sets a single commit as the base or head.
6. The commit sidebar lists every tag that points at the commit. A tag can be deleted locally; a
   checkbox removes it from a chosen remote first. The file list below has the same substring filter
   and highlight as Changes.

Remote refs reflect the last fetch. The drawer shows a **Fetch** action and the last fetch time; it
never fetches in the background.

### 3.3 Compare branches, including remote branches

1. Open **Compare** from the History or Branches tab. In History, open a commit and Ctrl/Cmd-click
   one other commit; this opens `Both` mode for a direct commit-to-commit diff with the opened
   commit as base.
2. Pick **base** and **head** from local branches, remote-tracking branches or individual commits.
   A commit used as base or head stays visible in the selector as a short hash marked `commit`;
   commits are not listed as options.
3. The drawer shows `ahead` / `behind`, the merge base, the commits unique to each side and the
   changed files.
4. Select a commit to see its own patch, or select files to narrow the full branch diff.
5. Copy the deep link and reopen it later; the route survives reloads.
6. After a fetch, newly available remote branches appear without restarting the app.

The base and head branch selection is part of the Git URL. It survives the Compare drawer, tab
switches and reloads, and the same applies to the opened commit and its HEAD in History. Both file
lists in Compare have their own substring filter and highlight matching paths.

### 3.4 Squash-merge a source worktree into main

1. Open the source worktree and choose **Squash into main** (or pick another target worktree).
2. Tachograph checks that the target is clean and has no operation in progress, then takes a
   checkpoint snapshot of the target.
3. The dialog shows the source branch, the target, the commits that will be squashed and a mandatory
   message field. When the source contributes exactly one commit, its full message (subject and
   body) is prefilled as a suggestion. With multiple source commits the field starts empty and the
   user must describe the integrated change. The suggestion is editable and never committed
   automatically.
4. Tachograph runs `git merge --squash --no-commit <source>` in the target worktree.
5. On success, it creates one commit with the user's message. No merge commit is created.
6. On conflict, the operation ends as `conflicted`. Tachograph lists the conflicted paths, offers
   **Abort squash** and points to the terminal for resolution. It does not resolve, stage as
   resolved or continue the squash.
7. After the commit, the target worktree gets a snapshot and the graph shows the new commit.

The default target is the project's main worktree (“Quell-main”). Another worktree can be selected
explicitly. The source worktree may be dirty; uncommitted source work is not part of the squash and
the dialog warns about it.

### 3.5 Sync a worktree

1. **Fetch** updates remote-tracking refs for the whole project. It never touches a worktree.
2. **Pull** fetches, then fast-forwards the current branch when possible. If the branch has
   diverged, the operation stops with a clear message; there is no silent rebase and no merge action
   in Tachograph. Divergence is resolved in a terminal.
3. **Push** pushes the current branch to its configured upstream. A branch without an upstream can
   be published with an explicit remote selection (`git push -u <remote> <branch>`).
4. A rejected push is reported as `rejected`; Tachograph never retries with force.
5. Uncommitted changes are never pushed and never included in a pull or squash. The UI warns when
   the worktree is dirty.

### 3.6 Recover from a failed operation

- Every pull and squash merge first creates a labelled checkpoint snapshot (`pre-pull`,
  `pre-squash …`).
- The operation result names the checkpoint hash and links to the timeline.
- A failed fetch or push does not mutate the worktree.
- A conflicted squash leaves the standard pending-squash state in place; it survives a Tachograph
  restart because it is read from Git (`.git/SQUASH_MSG`, `ORIG_HEAD` and the unmerged index).
- **Abort squash** resets the target to the recorded pre-squash HEAD after an explicit danger
  confirmation. Git's `git merge --abort` does not work for `--squash` because no `MERGE_HEAD`
  exists; the implementation must use the recorded checkpoint/`ORIG_HEAD` and verify it.
- There is no **Continue squash** action. A conflicted squash is finished outside Tachograph, in a
  terminal or with plain Git; Tachograph only detects the pending state and can abort it.

---

## 4. Product decisions (recommended defaults)

| Decision | Recommendation | Reason |
| --- | --- | --- |
| Product shape | Focused workflow layer, not a full Git client | Keeps the local-history identity and the safety surface small |
| Staging granularity | File-level by default; explicit hunk and line selection for modified files | Enough for agent progress, with an opt-in for partial commits |
| Commit scope | Only explicitly staged changes | Predictable; no hidden `-a` |
| Stage-all | Explicit action with a secret-pattern warning | Keeps secrets visible without silently blocking legitimate files |
| Amend | Not in the first release | Rewrites local history and needs stronger warnings |
| History graph | Project-level structured graph with all refs | The graph is a central source function attached to the project, not to one worktree |
| Graph scope | Always all refs, including local and remote branches | Remote branches are part of the requested review flow |
| Compare refs | Local, remote-tracking and individual commits | Remote branches are explicitly in scope |
| Network access | Only on explicit user action | Preserves the current “never fetches by itself” guarantee |
| Pull default | Fast-forward only; a diverged branch stops and is resolved outside Tachograph | Never rewrites local commits and keeps conflict resolution out of scope |
| Rebase | Deferred; not part of the first implementation | Rebase rewrites history and needs stronger warnings |
| Merge default | Squash merge with a mandatory, editable message; a single source commit supplies a suggestion | Matches the requested integration workflow; no merge commit |
| Squash target | Main worktree by default, other worktree selectable | “Quell-main” is the normal destination |
| Dirty target | Refuse pull and squash on tracked changes; let Git reject untracked overwrites | Tachograph cannot commit the user's work and must not stash silently |
| Dirty source | Allow squash, but warn | A squash uses commits; uncommitted source work is not included |
| Checkpoint | Snapshot + label before pull/squash | Recovery without touching project history |
| Squash abort | Confirmed: reset target to recorded pre-squash HEAD after a danger confirmation | `git merge --abort` is not available for `--squash` |
| Conflict handling | Detect, list and abort only; resolution and continue are out of scope | Git remains the source of truth; Tachograph stays out of the conflict editor business |
| Push | Upstream only; `-u` on explicit publish; never force | Predictable and safe |
| Operation progress | Background job per project, surfaced over SSE | Network and merge operations can exceed a request timeout |
| Operation history | In memory for the session; conflict state read from Git | No new durable state file for transient data |
| Review comments | Not in the first release; possible local annotations later | Remote review semantics are out of scope |
| Credentials | Git credential helper/SSH agent only; fail clearly without a TTY | Authentication stays with Git; no secret storage in Tachograph |

---

## 5. Current foundation and gaps

### Already available

- `internal/discovery` resolves projects and worktrees, including paths, branches and HEAD.
- `internal/history` provides stable worktree IDs, snapshots, labels, timeline, revert and a shared
  diff renderer (`delta`, `difftastic`, `git diff`).
- `internal/app/dirty.go` already reads `git status --porcelain=v2 --branch` and exposes dirty,
  upstream, ahead and behind state.
- The SSE status stream, project/worktree cards, timeline drawer and deep-link router are in place.
- `gitcmd.ShouldLog` already classifies `fetch`, `push`, `pull`, `merge` and related commands as
  writes for debug logging.
- The CLI already acts as a client of the running service (`apply`, `shell`).

### Missing

- File-level change listing, staging and committing in the project worktree.
- A branch inventory independent of worktrees (branches without a checkout, remote-tracking refs).
- A project-level commit graph with lanes, all refs and ref chips.
- A read/write Git engine outside the history store.
- Operation state, progress, cancellation and conflict reporting.
- A gate that prevents the recorder from snapshotting a worktree while Git mutates it.
- Branch comparison API and UI, including remote refs.
- Squash-merge support with a custom message and a safe abort path.
- Loopback API hardening for mutating endpoints (origin/host checks).
- Shared diff rendering for project refs; the current renderer is bound to the history placeholder.
- CLI verbs for changes, commit, graph, sync, squash merge and compare.

---

## 6. Architecture

### 6.1 New package: `internal/gitflow`

`gitflow` owns read and write operations on the **project repository**, not on the history store.
It never receives a raw command line from the API; it receives validated paths, refs and options.

```text
internal/gitflow/
  engine.go        Engine, timeouts, git runner, locale and environment
  inventory.go     branch/worktree inventory, upstream and operation state
  changes.go       status parsing and diff source for staged/unstaged files
  commit.go        file-level stage, unstage and commit
  graph.go         commit graph with lanes and ref decorations
  compare.go       merge base, ahead/behind, commits, files, patch
  sync.go          fetch, pull, push
  squash.go        squash preview, merge, commit and abort
  validate.go      registered paths, branch refs, option-injection guards
  operation.go     Operation, Manager, per-project serialization
  *_test.go        integration tests against temp repositories and a bare remote
```

Core types:

```go
type ChangeFile struct {
    Path     string
    OldPath  string
    Status   string // M, A, D, R, C, U, ?
    Staged   bool
    Unstaged bool
    Untracked bool
}

type Branch struct {
    Name         string
    Ref          string
    Commit       string
    Subject      string
    Author       string
    Time         string
    Upstream     string
    Ahead        int
    Behind       int
    WorktreePath string
    Current      bool
    Main         bool
    Remote       bool
}

type GraphCommit struct {
    Hash    string
    Parents []string
    Refs    []string
    Subject string
    Author  string
    Time    string
    Lane    int
    ParentLanes []int
    Deletable bool
}

type WorktreeState struct {
    Path       string
    Branch     string
    Dirty      bool
    Conflicts  []string
    Squash     bool
    Rebase     bool
    CherryPick bool
}

type Inventory struct {
    Project    ProjectRef
    Branches   []Branch
    Worktrees  []WorktreeState
    Remotes    []string
    Operations []Operation
}

type Compare struct {
    Base       Ref
    Head       Ref
    MergeBase  string
    Ahead      int
    Behind     int
    Mode       string // feature (base...head) or both (base..head)
    Commits    []Commit
    Files      []SnapshotFile
    Diff       string
    DiffTool   string
    Truncated  bool
}

type SquashOptions struct {
    Target         string
    Source         string
    Message        string
    AllowUnrelated bool
}

type SquashPreview struct {
    Target           string
    Source           string
    TargetHead       string
    SourceHead       string
    Commits          []Commit
    Ahead            int
    Behind           int
    Clean            bool
    Unrelated        bool
    SuggestedMessage string // full message of the single source commit, otherwise empty
}

type Diff struct {
    Patch     string
    DiffTool  string
    Truncated bool
}

type Graph struct {
    Refs    []string
    Commits []GraphCommit
    Limit   int
    Skip    int
    HasMore bool
}

type Result struct {
    OperationID string
    State       string
    Output      string
    Checkpoint  string
    Commit      string
    Conflicts   []string
    Branch      string   // sync operations
    Upstream    string
    RemovedRefs []string // fetch --prune
    Ahead       int
    Behind      int
}
```

`CommitDetail` reuses the existing `history.SnapshotDetail` JSON shape (hash, parent, time, subject,
files, file, diff, diffTool, truncated) but is produced from the project repository.

`Engine` methods:

```go
// Project-level reads: any worktree path of the project resolves the common
// repository; the UI addresses these calls by project ID.
func (e *Engine) Inventory(ctx context.Context, projectPath string) (Inventory, error)
func (e *Engine) Graph(ctx context.Context, projectPath string, limit, skip int) (Graph, error)
func (e *Engine) Compare(ctx context.Context, projectPath, base, head, mode, file string) (Compare, error)
func (e *Engine) CommitDetail(ctx context.Context, projectPath, hash string, files []string) (CommitDetail, error)
func (e *Engine) SquashPreview(ctx context.Context, targetPath, source string) (SquashPreview, error)

// Worktree-level operations.
func (e *Engine) Changes(ctx context.Context, worktreePath string) ([]ChangeFile, error)
func (e *Engine) Diff(ctx context.Context, worktreePath, file string, staged bool) (Diff, error)
func (e *Engine) Stage(ctx context.Context, worktreePath string, files []string, all bool) (Result, error)
func (e *Engine) Unstage(ctx context.Context, worktreePath string, files []string, all bool) (Result, error)
func (e *Engine) Commit(ctx context.Context, worktreePath, message string) (Result, error)
func (e *Engine) Fetch(ctx context.Context, worktreePath string, prune bool) (Result, error)
func (e *Engine) Pull(ctx context.Context, worktreePath, strategy string) (Result, error)
func (e *Engine) Push(ctx context.Context, worktreePath string, publish bool, remote string) (Result, error)
func (e *Engine) Squash(ctx context.Context, opts SquashOptions) (Result, error)
func (e *Engine) AbortSquash(ctx context.Context, targetPath string) (Result, error)
```

Rules:

- Resolve every worktree path through the app's known-worktree registry before calling `gitflow`.
- Resolve every branch through the inventory or `git rev-parse --verify <ref>^{commit}`; never pass
  an arbitrary revision expression to `git merge`, `git push` or `git pull`.
- Reject refs that start with `-`, contain whitespace/control characters or fail
  `git check-ref-format --branch`.
- Run git with `LC_ALL=C`, `GIT_TERMINAL_PROMPT=0`, no shell and a context timeout.
- Use `--no-optional-locks` for read-only probes so background reads do not write the index.
- Never use `--force`, `--force-with-lease` or `--mirror`.
- `fetch` uses `--prune` by default because stale remote-tracking refs confuse review; the result
  lists removed refs. The `git.fetchPrune` setting can disable it.
- Never set `commit.gpgsign=false` or bypass hooks. If signing or a hook prompts, the operation
  fails with the captured output and a clear message.

### 6.2 Changes, staging and commit

`Changes` parses `git status --porcelain=v2 --branch --untracked-files=all` and keeps the staged and
unstaged state of every path:

- `M`, `A`, `D`, `R`, `C`, `U` and `?` map to a UI status.
- Renames retain `OldPath` for display.
- Ignored files stay hidden; they are not part of a commit unless explicitly forced, which the UI
  does not offer.
- The file diff endpoint uses the shared renderer with `--cached` for staged files and the worktree
  diff for unstaged files. An untracked file has no index entry: its preview uses
  `git diff --no-index` against the platform null device, with a bounded plain-text/binary fallback.

`Stage` and `Unstage` accept either a validated file list or `all`:

- `git add -- <files>` for staging; `git reset -q HEAD -- <files>` for unstaging.
- A new file in an untouched repository has no `HEAD`; unstaging falls back to
  `git rm --cached -- <file>` for an added path.
- Paths must be relative, clean, inside the worktree and not start with `-`.
- `Stage all` expands to the current change list, shows the same secret warnings and sends explicit
  paths; it never silently includes ignored files.
- `Stage` and `Unstage` reject a worktree with unmerged entries or a pending squash (`SQUASH_MSG`)
  with `409` and a terminal hint. Conflict resolution and stage-as-resolved are out of scope; only
  **Abort squash** is available in Tachograph.

`Commit` runs `git commit -m <message>` and is rejected when:

- the message is empty after trimming,
- there are no staged changes,
- an unmerged index or a pending squash exists (resolve or abort outside Tachograph),
- another operation holds the project slot.

The commit message is sent as one `-m` argument; Git accepts multi-line text. Tachograph does not
enforce Conventional Commits; repository conventions remain the user's choice.

### 6.3 Project history graph

`Graph` is a project-level read. It returns a structured window of commits instead of raw
`git log --graph` text and always uses all refs:

- Revision argument: `--all`, which includes `refs/heads/*`, `refs/remotes/*` after a fetch, tags
  and other refs.
- Format: `%H`, `%P`, `%aI`, `%an`, `%D`, `%s` with `--topo-order` or `--date-order`.
- Ref decorations are split into chips (`main`, `feature/x`, `origin/main`, tags).
- Lanes are computed in Go for the requested window. Each commit carries its lane and the lane of
  every parent edge, so the UI can draw continuous vertical lanes and curved merge connections.
  Parent edges that leave the window are drawn to the edge; deep links address commits, not lane
  positions.
- The response includes the refs and the graph window limit so the UI can show “load older” and
  explain that lane positions are recomputed per window.
- There is no current/local/all scope switch: the project graph is always complete. Ref chips and
  the Branches tab provide the context for selecting a branch or commit for comparison.

The graph is read-only. Clicking a commit opens the existing commit detail shape (files + patch),
and **Compare from here** seeds the base or head selector.

### 6.4 Operation manager

Add `gitflow.Manager` as the app-level job runner:

- One in-flight operation per project (common Git directory). This prevents fetch/pull/squash/commit
  races on the same repository while still allowing different projects to work in parallel.
- An operation has an ID, kind, project, worktree, state, timestamps, exit code, bounded output and
  optional conflicts.
- States: `queued`, `running`, `succeeded`, `failed`, `rejected`, `conflicted`, `cancelled`.
- The manager publishes changes through the existing `notifyStatus()` path. `Status` gains an
  `operations` list (active first, newest last, bounded to 50). The UI reuses SSE and does not poll.
  When an operation finishes, the app also calls `dirty.wakeUp()` so the dirty/ahead/behind markers
  refresh immediately.
- On app shutdown, running operations are cancelled and marked `cancelled`. `Manager.Cancel` stops a
  queued operation or a running fetch; a running pull, push, commit, squash or abort is not
  interrupted because it may already have written a ref or the worktree.
- Pending squash state is read from Git (`.git/SQUASH_MSG`, `ORIG_HEAD`, unmerged index entries), so
  it survives a restart. The operation manager does not persist transient progress.

HTTP endpoints return `202 Accepted` with the operation; the UI watches the operation through the
status stream. The CLI waits for completion by following the same status payload.

### 6.5 Snapshot gate

The recorder and Git operations must not overlap on one worktree. A pull or squash must never be
snapshotted halfway through, and a commit must not race the recorder's view of the worktree.

Add a small per-worktree gate:

```go
type Gate struct { /* map[path]*sync.RWMutex */ }

func (g *Gate) Read(path string, fn func() error) error   // recorder snapshot
func (g *Gate) Write(path string, fn func() error) error  // stage, commit, pull, squash, abort
```

- `recorder.Supervisor` takes the read lock around a snapshot.
- `gitflow.Manager` takes the write lock around mutating worktree/index operations.
- `fetch` only writes refs; it may run without the worktree gate but still holds the project operation
  slot.
- The checkpoint snapshot is taken **before** the write lock, then the clean check runs **inside**
  the write lock. A user edit in between is therefore detected and aborts the operation.
- After a successful mutation, the manager releases the gate and calls `supervisor.Trigger(path)`,
  which records the post-operation state.

### 6.6 Shared diff rendering

Extract the diff rendering that currently lives in `internal/history/timeline.go` into
`internal/diffview`:

- Inputs: repository directory, from/to refs or worktree/index mode, optional pathspecs,
  `difft.Tool`, theme, tab width, file/byte caps.
- Outputs: patch text, tool name (`git`, `delta`, `difft`), truncated flag.
- Move `runDelta`, `runGitEnv`, tab expansion and the ANSI-preserving `difftastic` environment
  there; keep history-specific commit classification in `internal/history`.
- `history`, the changes view and `gitflow` all call `diffview.Render`.
- Add a shared Svelte `DiffView.svelte` that owns ANSI parsing, truncation and the `pre.diff` markup;
  `TimelineDrawer`, the Changes tab and the compare drawer all use it.

This avoids two subtly different diff implementations and keeps theme/tab behavior identical.

### 6.7 HTTP API

Project IDs resolve through the same project registry that builds the status payload; `path` must be
a known worktree. Graph, inventory, compare and commit detail are project-level reads; changes,
stage, commit, sync and squash are worktree-level actions.

```text
GET  /api/v1/git?project=<project-id>
     Project branch/worktree inventory, remotes and recent operations.

GET  /api/v1/git/changes?path=<worktree>
     Staged, unstaged and untracked files.

GET  /api/v1/git/safety?path=<worktree>
     Missing root .gitignore and staged binary files for the Changes banner.

GET  /api/v1/git/worktree/delete?path=<worktree>
POST /api/v1/git/worktree/delete    {"path": "...", "force": false}
     Remove a linked worktree and its local branch. `force` allows a dirty worktree.

GET  /api/v1/git/branch/delete?project=<project-id>&branch=<name>
POST /api/v1/git/branch/delete      {"project": "...", "branch": "...", "commit": "<hash>", "force": false}
     Remove a local branch without a worktree. `force` allows unmerged commits.

GET  /api/v1/git/push-all?project=<project-id>
POST /api/v1/git/push-all           {"project": "...", "paths": ["<worktree>", "..."]}
     Preview or push selected clean worktrees. Dirty and detached worktrees are not eligible.

GET  /api/v1/git/patch?path=<worktree>&file=<path>&staged=true|false
POST /api/v1/git/patch              {"path": "...", "file": "...", "staged": false, "fingerprint": "...", "hunks": [{"hunk": 0, "lines": [1, 2]}]}
     Read a parsed file patch or stage/unstage selected lines through the index only.

GET  /api/v1/git/diff?path=<worktree>&file=<path>&staged=true|false&theme=light|dark
     One file or the whole change set, through the shared diff renderer.

POST /api/v1/git/stage              {"path": "...", "files": ["src/a.go"], "all": false}
POST /api/v1/git/unstage            {"path": "...", "files": ["src/a.go"], "all": false}
POST /api/v1/git/commit             {"path": "...", "message": "..."}
GET  /api/v1/git/amend?path=<worktree>
POST /api/v1/git/amend              {"path": "...", "message": "...", "allowPublished": false, "sign": false, "expectedHead": "<hash>"}

GET  /api/v1/git/graph?project=<project-id>&limit=200&skip=0
     Project graph over all refs, with lanes and ref chips.

GET  /api/v1/git/compare?project=<project-id>&base=<ref>&head=<ref>&mode=feature|both&file=<path>
     Branch comparison. `mode=feature` diffs merge-base(base, head)..head;
     `mode=both` diffs base..head.

GET  /api/v1/git/commit?project=<project-id>&hash=<commit>&file=<path>
     One project commit with files and patch.

POST /api/v1/git/commit/delete     {"path": "<worktree>", "hash": "<commit>"}
     Drop the stash entry or jj keep ref that holds an unreferenced commit.

GET  /api/v1/git/squash?path=<target>&source=<branch>
     Squash preview: commits, ahead/behind, target cleanliness, unrelated flag and
     suggestedMessage (the full message of the single source commit, otherwise empty).

POST /api/v1/git/fetch              {"path": "..."}
POST /api/v1/git/pull               {"path": "...", "strategy": "ff-only"}
POST /api/v1/git/push               {"path": "...", "publish": false, "remote": "origin"}
POST /api/v1/git/operations/cancel  {"id": "op_..."}
GET  /api/v1/git/merge?path=<target>&source=<branch>
POST /api/v1/git/merge              {"path": "<target>", "source": "<branch>",
                                     "mode": "squash|merge|ff-only", "message": "...",
                                     "allowUnrelated": false}
POST /api/v1/git/merge/abort        {"path": "<target>"}
POST /api/v1/git/squash             {"path": "<target>", "source": "<branch>",
                                     "message": "...", "allowUnrelated": false}
POST /api/v1/git/squash/abort       {"path": "<target>"}
```

Responses:

```json
{
  "operation": {
    "id": "op_01J...",
    "kind": "squash",
    "project": "thought-keeper",
    "worktree": "/home/seba/Code/thought-keeper",
    "state": "running",
    "startedAt": "2026-11-15T10:00:00Z",
    "checkpoint": "1a2b3c4d",
    "message": "Add the workflow layer",
    "output": ""
  }
}
```

Error responses keep the existing `{"error": "..."}` shape. Input errors are `400`; unknown paths
are `404`; a conflicting active operation is `409`; a Git failure is reported in the operation and
is not turned into a generic `500`.

`GET /api/v1/git` payload (abridged):

```json
{
  "project": {"id": "3c0903a6f1d2", "name": "thought-keeper", "mainWorktree": "..."},
  "remotes": ["origin"],
  "branches": [
    {
      "name": "main",
      "commit": "d5e242b",
      "subject": "fix(activity): keep the feed unfiltered",
      "upstream": "origin/main",
      "ahead": 2,
      "behind": 0,
      "worktreePath": "/home/seba/Code/thought-keeper",
      "current": true,
      "main": true
    },
    {
      "name": "origin/feature/x",
      "commit": "8a7b6c5",
      "subject": "Add the workflow layer",
      "remote": true
    }
  ],
  "worktrees": [
    {
      "path": "/home/seba/Code/thought-keeper--feature-x",
      "branch": "feature/x",
      "dirty": false,
      "squash": false,
      "rebase": false,
      "conflicts": []
    }
  ],
  "operations": []
}
```

`GET /api/v1/git/graph` payload (abridged):

```json
{
  "refs": ["main", "feature/x", "origin/main", "origin/feature/x", "v0.13.1"],
  "commits": [
    {
      "hash": "8a7b6c5...",
      "parents": ["d5e242b..."],
      "refs": ["feature/x", "origin/feature/x"],
      "subject": "Add the workflow layer",
      "author": "Sebastian",
      "time": "2026-11-15T09:30:00Z",
      "lane": 0
    }
  ],
  "limit": 200,
  "skip": 0,
  "hasMore": true
}
```

### 6.8 Status and SSE

`Status` additions:

```go
type Status struct {
    // existing fields ...
    Operations []gitflow.Operation `json:"operations,omitempty"`
}
```

`ProjectStatus` gains a stable `ID` (12 hex chars of SHA-1 over the common Git directory) so graph
and compare links can address a project without embedding a path. Existing `WorktreeStatus` gains a
small conflict/squash summary, not the full inventory.

New activity kinds `stage`, `commit`, `fetch`, `pull`, `push`, `squash`, `squash-abort` use the
existing activity table. The last activity entry per worktree is still one
row, so a commit or merge result may replace a snapshot entry there; the full operation list stays
in the Git drawer.

### 6.9 Web UI

New pieces:

```text
web/src/components/GitDrawer.svelte          tabs: Changes, History, Branches
web/src/components/ChangesTab.svelte         file list, stage/unstage, diff, commit message
web/src/components/HistoryGraph.svelte       lanes, ref chips, commit selection
web/src/components/BranchCompareDrawer.svelte compare selectors, commits, files and patch
web/src/components/SquashDialog.svelte       source, target, commits and message
web/src/components/DiffView.svelte           shared ANSI/unified diff renderer
web/src/components/ui/Menu.svelte            small action menu for row actions (optional)
web/src/lib/git.ts                           typed API client
```

Routes:

```text
/git/<project-id>                                   open the Git drawer (History, all refs)
/git/<project-id>?tab=changes&worktree=<path>       focus the Changes tab for one worktree
/git/<project-id>?tab=changes&filter=<text>          filter the Changes file list
/git/<project-id>?tab=changes&file=<path>&staged=1   select a file and its staged side
/git/<project-id>?tab=history                       focus the project History graph
/git/<project-id>?tab=history&commit=<hash>&headCommit=<hash>
                                                    open a commit and mark the HEAD side
/git/<project-id>?tab=history&commit=<hash>&detailFile=<path>
                                                    select a file inside the commit
/git/<project-id>?tab=history&detailFilter=<text>    filter the commit file list
/git/<project-id>?tab=history&combineMode=1&combine=<hash>&combine=<hash>
                                                    keep the combine selection
/git/<project-id>?tab=branches                      focus the branch inventory
/git/<project-id>?tab=branches&base=<ref>&head=<ref>
                                                    keep the branch compare selection
/compare/<project-id>?base=<ref>&head=<ref>&file=…  open the compare drawer
/compare/<project-id>/<commit>?base=…&head=…&detailFile=<path>
                                                    open one commit and select a file
/compare/<project-id>?filter=<text>&detailFilter=<text>
                                                    filter both compare file lists
```

All view selections and file filters are part of the URL. `file`/`staged` select a Changes file and
side, `detailFile` selects a file inside a commit, `combineMode`/`combine` keep a combine selection,
and `filter`/`detailFilter` are the primary and detail list filters. They survive reloads, tab and
commit navigation, back/forward and shared links; typing updates the current entry with replace, so
it does not flood the history.

Project panel changes:

- Add a **Git** icon in the project header, next to the history-repository and timeline buttons. It
  opens the project drawer on the History tab with the all-refs graph.
- Make the `↑N ↓M` `SyncBadge` clickable; it opens the Git drawer at the main worktree.
- Show a small conflict/squash lamp on a worktree with unresolved state.

Worktree row changes:

- Add one **Git** action that opens the drawer on the Changes tab for this worktree.
- Do not add separate stage/commit/sync icons to every row; the drawer keeps the list compact.

Git drawer tabs:

**Changes**

- Staged and unstaged sections, plus untracked files.
- File status, path, stage/unstage action and a per-file diff.
- `Stage all` and `Unstage all` with explicit warnings.
- Commit message textarea, commit button and the staged file count.
- In a pending squash, a **Conflict** banner lists the unmerged paths and offers **Abort squash**
  plus a copyable terminal hint. Staging, unstaging and committing are disabled; Tachograph does not
  resolve, stage as resolved or continue the squash.
- Warning for known secret patterns before staging.

**History**

- Always the complete project graph over all refs; no per-worktree scope switch.
- SVG/HTML graph lanes with commit rows, ref chips (local, remote and tags), author and relative
  time.
- Commit detail with files and patch.
- **Compare from here** actions for base/head.
- **Fetch** and last-fetch indicator.

**Branches**

- Worktree/branch list with upstream, `↑N ↓M`, dirty marker and last commit.
- Per-row actions: **Pull**, **Push** (or **Publish**), **Squash into main…**, **Compare**.
- Remote branches are selectable as compare base/head and are visible in the graph.
- Operation strip: current state, progress text, elapsed time, output disclosure. **Cancel** is
  offered only while an operation has not yet started a ref or worktree write (normally a queued
  job or a fetch); a running pull, push, commit or squash is not cancellable.

**Squash dialog**

- Source branch, target worktree (default main), commit count and commit subjects.
- Mandatory, editable commit message. If the source contributes exactly one commit, its full
  message is prefilled as a suggestion; with multiple commits the field starts empty. The commit
  button stays disabled while the message is empty.
- Clean-target check, dirty-source warning, unrelated-history warning.
- On conflict: conflicted paths, **Abort squash**, and a copyable terminal hint. No resolve, stage-as-
  resolved or continue action.

Confirmations:

- Commit: staged file count and message preview; no confirmation for a normal commit if the staged
  set is visible, but the button names the action.
- Push: branch, remote, commit count, dirty warning; no force option.
- Pull: branch, upstream, incoming commit count, checkpoint notice.
- Squash: source, target, message, dirty-source warning, unrelated-history warning.
- Abort squash: danger-styled; explains that conflict-resolution edits are discarded and untracked
  files created after the merge are not removed.

### 6.10 CLI

Add flat verbs that act as clients of the running service, following `apply` and `shell`. These are
also the integration point for agentic work:

```text
tachograph changes [--json] [PATH]
tachograph stage [PATH...] [--all]
tachograph unstage [PATH...] [--all]
tachograph commit -m MESSAGE [--json]
tachograph graph [--limit N] [--json]
tachograph compare BASE [HEAD] [--file PATH] [--json]
tachograph fetch
tachograph pull
tachograph push [--set-upstream] [--remote NAME]
tachograph squash SOURCE -m MESSAGE [--into PATH] [--allow-unrelated]
tachograph squash SOURCE --preview [--json]
tachograph squash --abort
```

- Resolve the current worktree through the status API, like `tachograph shell`.
- Refuse when the current directory is not a managed worktree.
- `changes --json` returns the same file list as the API, so an agent can decide what to stage.
- `stage`/`unstage` accept paths relative to the worktree; `--all` is explicit.
- `commit` requires `-m`; no implicit `-a`.
- `squash` defaults to the project's main worktree and requires `-m`. `--preview` prints the commits,
  target state and `suggestedMessage` without changing anything.
- `graph` and `compare` are project-level reads resolved from the current worktree; both support
  `--json` for scripts and a human-readable default for terminals.
- Print a one-line result and the checkpoint hash; exit non-zero on failure or conflict.

Agent workflow example:

```bash
cd "$TACHOGRAPH_WORKTREE"
tachograph changes --json
tachograph stage src/ internal/
tachograph commit -m "Add the workflow layer"
tachograph graph
tachograph compare main origin/main --json
tachograph squash feature/workflow -m "Add the workflow layer"
# then, from the main worktree, publish the squash commit:
tachograph push
```

The same operations are available in the UI; the CLI exists so an agent can complete the loop
without a terminal UI and without inventing its own Git argument handling.

### 6.11 Configuration

Add a small `git` block, with defaults that match the decisions above:

```yaml
git:
  pull: ff-only          # fast-forward only; divergence is handled outside Tachograph
  merge: squash          # squash for now; other modes are a later addition
  fetchPrune: true
  allowUnrelatedHistories: false
  graphLimit: 200
  timeout: 2m
  outputLimit: 16384
```

- `pull` is fast-forward only. A diverged branch stops with a clear message and is resolved outside
  Tachograph; there is no merge-upstream action in this release.
- `allowUnrelatedHistories` is a config-level opt-in; the UI still asks per squash.
- `graphLimit` bounds the default graph window; the UI can load older commits explicitly.
- `timeout` applies per Git process; `outputLimit` bounds the operation log stored in memory and
  shown in the UI.
- No `fetchOnStart` and no interval. The current "never fetches by itself" statement remains true.

---

## 7. Safety model

### 7.1 Preflight checks

For every mutating operation:

- The worktree path is registered and exists.
- The current branch is not detached for commit, pull or squash; compare, graph, inventory and
  staging remain available in a detached HEAD, but committing there is rejected because the commit
  would be easy to lose.
- No squash, merge, rebase or cherry-pick is already in progress, except for the matching
  abort action.
- The target has no staged or unstaged changes to tracked files and no unmerged entries. Untracked
  files are allowed unless the incoming change would overwrite them; Git rejects that case.
- The source branch resolves to a commit and is in the project.
- The source and target are not the same worktree or branch.
- The operation slot for the project is free.
- A checkpoint snapshot exists before a mutating pull or squash.

### 7.2 Staging and commit safety

- Only explicit paths are staged; `all` is a separate, visible choice.
- Known secret patterns (`.env`, `.env.*`, `*.pem`, `*.key`, `id_rsa`, `id_ed25519`, excluding
  `.env.example`, `*.example` and `*.sample`) are highlighted in the file list before staging. They
  are not silently blocked, because a repository may intentionally track an example or fixture.
- Commit only staged changes; no implicit `-a`, no amend.
- Hooks and commit signing run normally. A hook that modifies files is visible in the refreshed
  change list after the commit.
- If a hook fails, the commit operation fails; staged changes remain staged and can be retried.
- The recorder snapshots after a successful commit, so the new branch/HEAD is part of the timeline
  context.

### 7.3 Squash merge specifics

- `git merge --squash --no-commit <source>` does **not** create `MERGE_HEAD`; `git merge --abort`
  therefore cannot be used.
- After a successful squash, `SQUASH_MSG` exists and the changes are staged. Tachograph commits them
  with the user's message; no merge commit is created.
- After a conflict, `SQUASH_MSG`, `ORIG_HEAD` and unmerged index entries describe the pending state.
- Abort uses the recorded pre-squash HEAD (and verifies `ORIG_HEAD` when available):
  `git reset --hard <pre-squash HEAD>`. This restores tracked changes and removes staged additions
  created by the squash; it does not remove untracked files created by the user during conflict
  resolution. The UI states this explicitly.
- There is no continue path. A conflicted squash is finished outside Tachograph with plain Git; the
  UI only lists the conflict and offers abort. Stage, unstage and commit are rejected while the
  pending squash exists.
- The squash message is mandatory, editable and bounded in length. If the source contributes exactly
  one commit, its full message is offered as a suggestion; with multiple commits the field starts
  empty. A suggestion is never committed automatically.
- `--allow-unrelated-histories` is opt-in and confirmed per operation.

### 7.4 Network and credentials

- `GIT_TERMINAL_PROMPT=0` prevents a hidden password prompt from hanging the app.
- Authentication is delegated to Git: the user's credential helper, SSH agent and SSH configuration
  are used unchanged. No in-app credential prompt is planned.
- If authentication needs a terminal, the operation fails with the captured message and a hint:
  run the same command in `tachograph shell` or a terminal.
- No credentials are stored by Tachograph, logged or included in the operation output beyond what
  Git itself prints.
- HTTPS tokens in remote URLs are redacted from operation output before it is stored or shown.

### 7.5 API hardening

Because the API can now mutate repositories, commit and contact remotes:

- Keep the listener on `127.0.0.1`.
- Reject mutating requests with a non-empty `Origin` that is not the app's own origin.
- Validate the `Host` header against the configured loopback address to reduce DNS-rebinding risk.
- Require `Content-Type: application/json` for JSON bodies; keep the existing 405 behavior for
  wrong methods.
- Keep the CLI working without an `Origin` header; only an absent origin is accepted for non-browser
  clients.
- Never accept a raw command or an arbitrary `git` argument list from the API.

### 7.6 Concurrency and failure handling

- One operation per project, serialized by `gitflow.Manager`.
- Recorder snapshots and mutations are separated by the per-worktree gate.
- All Git commands have a timeout and a bounded output buffer.
- A killed app leaves standard Git state in place; the next inventory reports an interrupted squash,
  merge or rebase instead of pretending it is clean.
- A failed post-operation snapshot is reported but does not undo the Git operation.
- Checkpoint snapshots are ordinary history snapshots; compaction and labels continue to work
  unchanged.

### 7.7 What Tachograph will not do

- It will not stage or commit anything without an explicit user/CLI action.
- It will not stage hunks or lines implicitly; partial staging happens only through the explicit
  line selection view.
- It will not amend, rebase, cherry-pick, revert, checkout, switch, stash or clean.
- It will not run `git reset` except for the explicitly confirmed abort of a pending squash merge
  (against the recorded pre-squash HEAD) and the tip-only commit combine, which resets to the
  selected range's parent and immediately creates the replacement commit.
- It will not resolve conflicts, choose sides, mark files resolved, stage as resolved or continue a
  conflicted squash. Conflict resolution belongs to the terminal and plain Git.
- It will not force-push, delete remote branches or rewrite published commits without an explicit
  opt-in; the combine flow warns before rewriting commits that exist upstream.
- It will not merge a diverged upstream or rebase during a pull. A pull is fast-forward only and
  stops with the ahead/behind counts when the branch diverged.
- It will not push snapshot branches.
- It will not run network operations in the background.

---

## 8. Milestones

### M1 — Branch inventory, history graph and review (read-only)

Deliver the review flow first; it is useful on its own and has no mutation risk.

- [x] Add `internal/gitflow` engine, validation and inventory parsing.
- [x] Parse `git worktree list --porcelain`, `git for-each-ref`, upstream tracking, operation state and
      local/remote refs.
- [x] Implement project-level `Graph` over all refs, with ref decorations and lane layout.
- [x] Implement `Compare` with `merge-base`, ahead/behind, commits, files and a bounded patch.
- [x] Implement per-commit detail for review drill-down.
- [x] Extract `internal/diffview` from `internal/history` and make both callers use it.
- [x] Add `GET /api/v1/git?project=`, `/git/graph?project=`, `/git/compare?project=` and
      `/git/commit?project=`.
- [x] Add `ProjectStatus.ID` and deep-linkable project identity.
- [x] Add `GitDrawer.svelte` with project History/Branches tabs, `HistoryGraph.svelte`,
      `BranchCompareDrawer.svelte`, `DiffView.svelte` and `web/src/lib/git.ts`.
- [x] Add `/git/<project-id>` and `/compare/<project-id>` routes with query state and reload fallback.
- [x] Add `tachograph graph` and `tachograph compare`.
- [x] Tests: inventory, remote refs, all-refs graph/lanes, compare counts/commits/files, file filter,
      rename, unrelated histories, commit detail, invalid refs, unknown projects.
- [ ] Manual check: project graph with merges, local/remote/tag refs, keyboard navigation, light/dark
      theme, ANSI diffs, copy link, browser back/forward.

**Acceptance:** the project Git drawer shows a commit graph over all refs, including local and remote
branches; two branches can be compared from the UI and CLI; the result includes accurate ahead/behind
counts, the unique commits, the file list and a patch rendered by the resolved diff tool. No mutating
endpoint exists yet.

### M2 — Changes, staging and commit

- [x] Implement `Changes` with staged/unstaged/untracked parsing and rename handling.
- [x] Implement `Diff` for staged and unstaged files through `diffview`.
- [x] Implement `Stage`/`Unstage` with explicit file lists and `all`.
- [x] Implement `Commit` with a required message, staged-only scope and unmerged-index rejection.
- [x] Add the per-worktree snapshot gate and wire it into `recorder.Supervisor` and local write
      operations.
- [x] Add `gitflow.Manager` with per-project serialization, operation states, bounded output and
      cancellation; local commit/stage operations run through it.
- [x] Add `GET /api/v1/git/changes`, `/git/diff`; `POST /git/stage`, `/git/unstage`, `/git/commit`;
      expose commit operations through `Status.Operations`.
- [x] Add `ChangesTab.svelte` and the commit form; add secret-pattern warnings.
- [x] Add `tachograph changes`, `stage`, `unstage` and `commit` with `--json` where useful.
- [x] Trigger a snapshot and `dirty.wakeUp()` after a successful commit.
- [x] Persist the parsed project graph below `$XDG_DATA_HOME/tachograph/git` (or
      `~/.local/share/tachograph/git`) and read only commits after the cached ref tips on later
      loads.
- [x] Tests: status parsing, rename, untracked, staged/unstaged diff, stage/unstage all, commit
      message validation, empty stage set, hook failure, unmerged rejection, gate, detached HEAD.
- [ ] Manual check: stage/unstage, partial staging, large file list, pre-commit hook, commit signing,
      secret warning, CLI round-trip for an agent.

**Acceptance:** the user can review, stage and commit file-level progress in a source worktree from
the UI and CLI; only staged changes are committed; a failed hook leaves the staged set intact.

### M3 — Sync on top of the operation manager

- [x] Extend `gitflow.Manager` with network operations, per-operation cancellation and bounded
      output. A fetch may be cancelled; pull, push, commit and squash are not interruptible.
- [x] Add pre-operation checkpoint snapshots with labels (`pre-pull`, `pre-squash …`).
- [x] Implement `Fetch` (`git fetch --all --prune` by default) and expose removed-ref information.
- [x] Implement `Pull`: fetch, classify up-to-date / fast-forward / diverged; ff-only only.
- [x] Implement `Push`: upstream push, explicit publish with `-u`, rejected non-fast-forward state;
      never force.
- [x] Add `POST /api/v1/git/fetch`, `/pull`, `/push` and `/operations/cancel`; surface their
      operations through the existing `Status.Operations`.
- [x] Add operation activity kinds (`fetch`, `pull`, `push`) and SSE-driven refresh.
- [x] Add Branches-tab sync actions, confirmations, dirty/disabled states and operation strip.
- [x] Add `tachograph fetch`, `pull` and `push`.
- [x] Add API origin/host checks and redaction of credentials in operation output.
- [x] Tests: bare remote fetch/push/pull, divergence, dirty target, no upstream, non-fast-forward,
      authentication failure without a terminal prompt, gate blocks snapshots, checkpoint exists.
- [ ] Manual check: slow remote/cancel path, credential-helper path, SSH agent path, no TTY path,
      remote refs appear in graph and compare after fetch.

**Acceptance:** a user can fetch, fast-forward pull and push a branch from the UI and CLI; a
divergent pull stops safely with a clear terminal hint; every pull takes a checkpoint snapshot before
the mutation when the worktree has changes to record; a rejected push never retries with force;
remote branches appear in review after fetch.

### M4 — Squash merge into main

- [x] Implement `SquashPreview`: target clean, no operation in progress, source exists, source and
      target differ, merge-base and unrelated-history detection, source commit list and suggested
      message from a single source commit.
- [x] Record the pre-squash HEAD and take a checkpoint snapshot before touching the target.
- [x] Implement `git merge --squash --no-commit <source>` followed by `git commit -m <message>`.
- [x] Detect pending squash from `SQUASH_MSG`, `ORIG_HEAD` and unmerged entries.
- [x] Implement conflict detection and the conflicted path list; do not implement resolution,
      stage-as-resolved or continue.
- [x] Implement abort as `git reset --hard <pre-squash HEAD>` with a danger confirmation and the
      documented untracked-file caveat.
- [x] Reject stage, unstage and commit while a squash is pending with `409` and a terminal hint.
- [x] Add `GET /api/v1/git/squash` preview and `POST /api/v1/git/squash`, `/squash/abort`.
- [x] Add `SquashDialog.svelte`, conflict banner with abort and terminal hint.
- [x] Prefill the message only when the source contributes one commit; keep the field empty
      otherwise and disable the squash button until a message is entered.
- [x] Add `tachograph squash` including `--preview` and `--abort`.
- [x] Trigger a post-squash snapshot after success or abort.
- [x] Tests: clean squash, already up to date, dirty target, unrelated histories, conflict detection,
      abort restores pre-squash state, stage/commit rejected during a pending squash, hook failure,
      gate, mandatory custom message, single-commit message suggestion, empty message rejected, no
      merge commit created.
- [ ] Manual check: rename/delete conflict, source dirty, large squash, commit signing, target with
      untracked files, failure then abort and retry.

**Acceptance:** a source worktree branch can be squash-merged into the main worktree from the UI and
CLI with a mandatory custom message; a single source commit supplies an editable suggestion, while a
multi-commit source requires a user-written message; one ordinary commit is created; a conflict is
detected, listed and can be aborted, while resolution and continue remain terminal tasks. Tachograph
never resolves conflicts, stages a file as resolved or continues a conflicted squash.

### M5 — Integration and polish

- [x] Add the sync badge as the Git drawer entry point and conflict/squash lamps on worktree rows.
      The sync badge and every worktree row open the Branches tab for that worktree; the status
      payload carries a compact conflict/squash/merge/rebase/cherry-pick summary.
- [x] Add recent Git operations to the activity table without losing snapshot history. The newest
      finished operation per worktree is merged next to the snapshot entry, with a stable activity id.
- [x] Add copyable deep links for graph commits, compare state and squash results.
- [x] Mark stash tips, their direct index/untracked parents and direct jj keep refs as deletable
      when no branch, remote branch or tag contains them, and offer **Delete orphaned commit** in the
      History detail. The action drops the owning stash entry or deletes the keep ref and invalidates
      the graph cache; reachable history and ancestors of a kept commit are refused.
- [x] Add config parsing, validation and `config.example.yaml` entries for `git.*`; the UI reads the
      graph limit and unrelated-history opt-in from the status payload.
- [x] Add README sections: Changes, graph, compare, squash workflow, endpoints, CLI, safety rules,
      credential expectations.
- [x] Update `docs/plans/tachograph.md` with the new milestones and non-goals.
- [x] Add `docs/adr/0002-git-workflow-safety.md` for the workflow safety decisions (no background
      network, no force, no auto-resolution, checkpoint before mutation, shared snapshot gate, squash
      abort semantics).
- [x] Run `go test ./...`, `go vet ./...`, `pnpm run check`, `task build` and a manual end-to-end
      pass on a temp project with a bare remote.
- [x] Check accessibility: keyboard reachable actions, disabled reasons via tooltips and native
      browser focus behavior. Drawers do not install a synthetic focus trap.

**Acceptance:** the feature is discoverable from the existing project/worktree UI, documented and
covered by the same build, test and audit tasks as the rest of the app.

### M6 — Optional follow-ups (not required for the first release)

- [x] Hunk and line staging for partial commits. The diff header opens a line selection view for
      modified files. It stages or unstages selected added and deleted lines through
      `git apply --cached`, falls back to the whole-file action when every line is selected, and
      rejects a selection made against an older patch with a fingerprint. New, deleted, renamed,
      binary and missing-final-newline cases keep whole-file or whole-hunk safety boundaries.
- [x] Amend with a clear history-rewrite warning. The preview shows the current tip, staged and
      unstaged counts, the upstream state and whether the tip is signed; published history requires
      an explicit opt-in. The History detail exposes it for a checked-out worktree tip. Signing can
      be forced with `-S` (pre-selected when a key is configured and the tip is unsigned), and an
      `expectedHead` guard refuses the rewrite when the branch moved in the meantime.
- [x] Combine a contiguous run of commits that ends at the current branch tip into one ordinary
      commit, with a published-history opt-in. The rewrite uses reset --soft plus commit, so it
      never rebases or replays later commits and cannot hit a conflict.
- [x] Regular merge commit and fast-forward merge modes. The merge dialog switches between squash,
      merge commit and fast-forward; conflicts leave a pending merge with abort only.
- [ ] Explicit rebase-after-approval flow with warnings about published commits.
- [x] Compare a branch with the current working tree (`head=@WORKTREE`) for pre-commit review.
- [x] Delete worktrees together with their branches. Requires a clean worktree or an explicit force
      confirmation, removes the history placeholder/snapshot branch, and never deletes a remote
      branch. The Branches tab offers the action for linked worktrees, shows the unmerged commit
      count and clears the app, watcher and history records before the next scan.
- [x] Delete local branches that have no worktree. Use the safe merged-only check by default;
      unmerged branch deletion is a separate danger-styled choice. Remote branches stay untouched.
      The deletion carries the previewed commit and refuses to run when the branch moved.
- [x] History detail: show the full commit message body below the author and parent hash, not only
      the subject line. The commit detail API returns the `%b` body separately.
- [x] Changes layout: widen the sidebar so the commit message renders at roughly 80 columns, and
      make the sidebar collapsible. The diff keeps the full width when the sidebar is hidden and
      always fills the pane height; a warning chip in the diff header marks a truncated patch.
- [x] History layout: place the changed-file list to the left of the diff and make the commit
      sidebar collapsible. The file column uses the Changes width. A selected commit shrinks the
      graph to a compact rail that keeps the row heights and lane colors; clicking the hash again or
      the header close icon deselects it. The diff bar keeps the hash, subject and file scope
      visible when the sidebar is hidden. The opened commit is the base and Ctrl/Cmd-clicking one
      other commit marks it as head; both are compared in `Both` mode without adding commits to the
      selector lists. The `BASE`/`HEAD` labels are overlays, so the list never reflows. The opened
      commit and HEAD are URL-backed and survive Compare, tab switches and reloads.
- [x] Compare layout: reuse the History file-list-left and collapsible detail layout. The plain
      comparison also keeps the file list left of the diff, and both use the Changes width. Base,
      head and mode live in the drawer header; the back button returns to the Git view and selection
      that opened the comparison, with a History fallback for shared links.
      A commit used as base or head stays visible in its selector as a short hash marked `commit`,
      without listing commits as options.
- [x] Timeline layout: place the changed-file list to the left of the diff, use the Changes width
      and make the column collapsible. The patch fills the remaining height. The snapshot filter and
      the file list above it match a path or file-name substring and highlight matches. The global
      filter is applied to the snapshot file list as a base; the detail filter narrows within it and
      a note shows the pre-filtered count.
- [x] File list filters in Changes, History, Compare and Timeline. Each matches a full path or
      file-name substring case-insensitively, shows the filtered count and highlights every match.
      Every filter is URL state (`filter` for the primary list, `detailFilter` for the detail list),
      so reload, navigation, back/forward and shared links restore it.
- [x] Every view selection is URL state: Changes `file`/`staged`, History
      `commit`/`headCommit`/`detailFile`/`combineMode`/`combine`, Compare
      `base`/`head`/`mode`/`commit`/`file`/`detailFile`, and Timeline `hash`/`from`/`file`/`all`.
      Selections push a history entry; filter typing replaces the current one.
- [x] Show tags in the History commit detail and allow deleting a tag locally or, with an explicit
      remote choice, on the remote first so a failed remote request keeps the local tag.
- [x] Changes safety banner: show a permanent, non-dismissible warning while the root `.gitignore`
      is missing, a known secret path is staged, or a binary file is staged. The banner names the
      reason and the affected paths, spans both panes so it survives sidebar collapse, and clears
      only when the underlying state changes. `GET /api/v1/git/safety` provides the missing-ignore
      and staged-binary facts; the client adds the known secret patterns.
- [x] Detect a remote branch deleted with a pruning fetch. The inventory marks a local branch whose
      upstream is gone; the Branches tab shows an **upstream gone** chip, colors the upstream,
      disables Pull and summarizes the refs removed by the last fetch in the header.
- [ ] Local review annotations stored in the project history store, never pushed.
- [x] “Push all clean worktrees” batch action with a per-branch confirmation. The dialog lists
      every worktree, preselects clean ones, blocks dirty or detached worktrees and labels each
      branch as push or publish. The batch pushes the selected branches independently, never forces
      and never deletes a remote ref.
- [x] PR/MR link-out for remotes that support it (no API integration). GitHub, GitLab, Bitbucket,
      Azure DevOps and Forgejo/Codeberg remote URLs are derived from the inventory; the compare
      drawer links to the provider's compare or new-PR page. Azure DevOps handles both
      `dev.azure.com`/`visualstudio.com` HTTPS remotes and `ssh.dev.azure.com:v3/...` SSH remotes.
      The project list exposes the same action on linked worktrees, and the Branches tab on local
      branch rows.
- [x] Tagging: create lightweight or annotated tags at a commit, optionally push the new tag, and
      push existing tags from the Branches tab. Tag pushes are explicit, never forced and never
      include every tag implicitly. Commit details list their tags; deleting a tag can include the
      remote, which is deleted before the local ref.

---

## 9. Test plan

### Go integration tests

Use a temporary workspace with:

- a bare remote repository,
- a main worktree,
- one or more linked worktrees,
- a second clone for “remote advanced” scenarios,
- a feature branch with a clean squash and a conflicting squash.

Cover:

- inventory: local/remote branches, current/main flags, upstream, ahead/behind, worktree mapping;
- changes: staged, unstaged, untracked, rename, delete, unmerged, ignored files;
- diff: staged vs unstaged, file filter, theme, tab width;
- stage/unstage: selected files, all, new file, rename, path validation, secret warning source;
- commit: message required, only staged changes, empty index, hook failure, unmerged rejection,
  detached HEAD, post-commit snapshot trigger;
- graph: project-level all refs, local/remote/tag refs, lane layout, merge topology, pagination, ref
  chips;
- compare: feature/both modes, merge base, unique commits, files, file filter, rename, binary file,
  unrelated histories, cap/truncation, remote base/head;
- commit detail: metadata, file list, patch, invalid hash;
- fetch: updates remote-tracking refs, prunes stale refs, never touches a worktree;
- pull: up-to-date, fast-forward, diverged, dirty target, missing upstream, no network prompt;
- push: upstream, publish with `-u`, non-fast-forward rejection, never force, dirty worktree warning;
- squash: exactly one ordinary commit is created (no merge commit, no `MERGE_HEAD`), mandatory
  custom message, clean target, already up to date, dirty target, unrelated histories, conflict
  detection, stage/commit rejection during a pending squash, abort restores the pre-squash state,
  hook failure, `SQUASH_MSG` cleanup;
- gate: snapshot is blocked during a mutation and resumes afterwards;
- checkpoints: pre-pull/pre-squash snapshot exists and is labelled; no checkpoint when the operation
  fails preflight;
- validation: unknown path, detached HEAD, invalid ref, option-like ref, path outside a worktree;
- API: method/body validation, origin/host checks, 404/409 mapping, operation shape;
- isolation: project `HEAD`, index, branches and reflog are unchanged by recorder snapshots; only
  the target worktree is changed by pull/squash.

### Frontend checks

- `pnpm run check` (Svelte/TypeScript).
- Manual matrix: empty project, single worktree, multiple worktrees, detached HEAD, no upstream,
  dirty target, squash conflict, operation running, operation failed, graph with merges and remote
  refs, light/dark theme, narrow viewport, keyboard-only.
- Route checks: reload on `/git/...` and `/compare/...`, back/forward, copied deep link with file
  selection.

### Build and audit

- `task build`
- `go test ./...`
- `go vet ./...`
- `task audit` when dependencies change (none expected; the feature uses the Git CLI).

---

## 10. Risks and mitigations

| Risk | Impact | Mitigation |
| --- | --- | --- |
| Credential prompt hangs the app | High | `GIT_TERMINAL_PROMPT=0`, timeouts, clear terminal hint, no credential storage |
| Snapshot races a commit/pull/squash | High | Per-worktree read/write gate, clean check inside the write lock |
| Squash abort destroys conflict-resolution work | High | Danger confirmation, recorded pre-squash HEAD, explicit untracked-file caveat |
| Secret file gets staged by “stage all” | High | Secret-pattern warnings, explicit file list, no silent ignored files |
| Conflict UX encourages unsafe resolution | High | No resolution UI at all; detect and list only; abort; terminal hint |
| Force push or history rewrite by accident | High | No force flags, no rebase/amend, explicit confirmations |
| API mutation from a malicious page | High | Origin/Host checks, JSON content type, loopback listener |
| Hook or signing prompt | Medium | Inherit config, timeout, report output; do not bypass hooks |
| Long-running operations block the UI | Medium | Background manager, SSE, bounded output, cancellation |
| Git output is localized | Medium | `LC_ALL=C`, machine-readable porcelain formats |
| Large graphs or diffs slow the UI | Medium | Graph window limit, diff caps (500 files/256 KiB), lazy load |
| Operations leave a half-finished state after a crash | Medium | Read squash/merge/rebase state from Git; inventory reports it |
| Remote-tracking refs are stale without a fetch | Low | Existing ahead/behind is “as of last fetch”; fetch is explicit |
| Branch names with unusual characters | Low | Validate via `git check-ref-format`, pass arguments without a shell |

---

## 11. Confirmed decisions

| Topic | Decision |
| --- | --- |
| Staging granularity | File-level by default; hunk/line selection is explicit and index-only |
| Squash message | Mandatory; a single source commit supplies an editable suggestion, multiple commits require a user-written message |
| History graph | Project-level, always all refs, not a per-worktree view |
| Authentication | Git credential helper/SSH agent only; no in-app credential prompt |
| Merge mode | Squash, merge commit and fast-forward are available |
| Amend | Available with a history-rewrite warning and a published-history opt-in |
| Squash abort | Confirmed: `git reset --hard <pre-squash HEAD>` after a danger confirmation, with the pre-squash checkpoint visible |
| Conflict resolution | Not part of this task: no editor, no stage-as-resolved, no continue, no guided resolution |

---

## 12. Implementation order

```text
M1  inventory + graph + compare                 read-only, no safety risk
M2  changes + stage/commit + gate + manager     first write path, local only
M3  sync                                        network and refs
M4  squash merge + conflicts                    highest-risk write path
M5  integration, docs, accessibility            product finish
M6  optional follow-ups                         only after real usage feedback
```

Do not start M3 before the operation manager and the snapshot gate are tested; do not start M4
before M2 and M3 have proven checkpoint, gate and conflict behavior.

---

## 13. Documentation updates

- `README.md`: new “Git workflow” section with Changes, graph, compare, squash, API, CLI, safety
  rules and credential notes.
- `config.example.yaml`: `git.*` block.
- `docs/plans/tachograph.md`: M7 (workflow) milestone and updated non-goals.
- `docs/adr/`: one ADR for the workflow safety model, one for squash abort semantics, and one for
  the shared diff renderer if the extraction changes package boundaries.
- A local `AGENTS.md` in `internal/gitflow/` only if implementation uncovers non-obvious Git
  behavior worth preserving (for example, ref validation, `SQUASH_MSG` handling or worktree-state
  quirks).
