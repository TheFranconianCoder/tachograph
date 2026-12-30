# Git integration

Tachograph uses the installed **Git CLI** for every repository operation. It does not link a Git
library and does not reimplement Git semantics. The command line is never built as a shell string:
program and arguments are passed as an array to `exec.CommandContext`, so shell injection is not
possible and cancellation kills the Git process.

This document describes the exact interaction. For the recorder's data model, see
[Recording and history](recording.md). For the process around it, see [Architecture](architecture.md).

---

## Two separate repositories

### The project repository

This is the user's real repository. Tachograph reads and writes it only through `internal/gitflow`:
changes, staging, commits, merges, sync, tags, worktree removal, and branch removal.

### The history repository

This is Tachograph's own repository below the history root. It stores snapshots and is written only
by `internal/history`, including compaction.

The two are connected by a linked-worktree placeholder that points its `core.worktree` at the real
worktree. The project repository never receives snapshot commits, snapshot branches, or snapshot
reflog entries.

---

## Invocation conventions

The repository wrappers use the same invocation form (the lightweight discovery and status probes
use a smaller variant):

```text
git -c log.showSignature=false -C <directory> <subcommand> <arguments...>
```

`-C` selects the repository and, for `internal/gitflow`, the process working directory and `PWD`
are also set to the target worktree. Hooks therefore run in the worktree directory and a `mise x`
inside a hook resolves that worktree's local mise configuration. Concurrent Git processes still run
in different repositories without interfering with each other. `log.showSignature=false` keeps
signature verification text out of machine-readable output; signatures are read explicitly with the
`%G?` format placeholder.

The wrappers differ slightly by package:

| Package | Additional environment / options |
| --- | --- |
| `internal/history` | `-c log.showSignature=false`, `-C`; optional date environment for compaction. |
| `internal/gitflow` | `LC_ALL=C`, `GIT_TERMINAL_PROMPT=0`, `Dir` and `PWD` set to the target worktree; reads prepend `--no-optional-locks`. |
| `internal/diffview` | `LC_ALL=C`, `GIT_TERMINAL_PROMPT=0`, `GIT_OPTIONAL_LOCKS=0`. |
| `internal/discovery` | Plain `git -C <directory>`; read-only probes. |
| `internal/app/dirty.go` | `git --no-optional-locks -C <path> status ...`; five-second timeout. |

Properties shared by the wrappers:

- stdout and stderr are captured separately.
- A non-zero exit is an error that includes the subcommand and Git's stderr.
- Exit code 1 is treated as a normal answer for probes such as `diff --quiet`, `show-ref --verify
  --quiet`, `ls-files -u`, and `diff --no-index`.
- Commands run under a context, so a timeout or shutdown kills the process.
- Read-only probes use `--no-optional-locks` or `GIT_OPTIONAL_LOCKS=0` so a background read does not
  refresh the index and compete with the user's Git commands.
- Machine-readable formats are preferred: NUL separators (`-z`), `--porcelain=v2`, and
  NUL-delimited `--format` strings. Localized human output is never parsed.

`gitcmd.ShouldLog` classifies durable writes for `--debug` logging. `git add` stays silent because it
runs on every poll; the commit is the effective write.

---

## History store commands

### Creating the store

```bash
git init -b main
git config extensions.worktreeConfig true
git config user.name Tachograph
git config user.email tachograph@localhost
git config commit.gpgsign false
git commit --allow-empty -m "base: history initialized"
```

The signing setting applies only to the history repository. The project's own signing configuration
is untouched.

### Creating the placeholder

```bash
git worktree add --no-checkout -b wt/<worktree-dir> <placeholder>

git config --worktree core.worktree <real-worktree>
git config --worktree local-history.worktree <real-worktree>
git config --worktree local-history.project <project-id>
git config --worktree local-history.branch <branch>
git config --worktree local-history.historyBranch wt/<worktree-dir>
```

When the branch already exists, `-b` is omitted and the existing branch is reused.

### Taking a snapshot

```bash
git -C <placeholder> add -A --ignore-errors
git -C <placeholder> diff --cached --numstat
git -C <placeholder> commit -m "snap: <RFC3339> [<branch>@<head>]"
git -C <placeholder> rev-parse HEAD
```

`--ignore-errors` keeps one broken nested repository from blocking the whole worktree. Git reports
the affected paths; they are added to the history repository's `info/exclude` and the add is retried
once.

Because `core.worktree` points at the real directory, `git add -A` reads the real files but writes
only the placeholder's index. The project's index is never touched.

### Initialization baseline

```bash
git -C <placeholder> update-ref refs/tachograph/init/<worktree-dir> <hash>
```

The timeline for a linked worktree starts at this ref. Compaction protects the prefix through this
commit.

### Reading the history

```bash
git -C <placeholder> log --format=%H%x00%aI%x00%s ...
git -C <placeholder> diff-tree --no-commit-id --name-status -r <parent> <hash>
git -C <placeholder> show -s --format=%H%x00%P%x00%aI%x00%s <hash>
git -C <placeholder> rev-list --count <from>..<to>
git -C <placeholder> merge-base --is-ancestor <older> <newer>
```

### Compaction

```bash
git -C <repo> for-each-ref --format=%(refname) refs/heads/wt/
git -C <repo> log --reverse --format=%H%x00%T%x00%aI%x00%s <ref>
git -C <repo> commit-tree <tree> -p <parent> -m <message>
git -C <repo> update-ref <ref> <new-tip> <old-tip>
git -C <repo> reflog expire --expire=now --all
git -C <repo> gc --prune=now --quiet
```

`commit-tree` runs with `GIT_AUTHOR_DATE` and `GIT_COMMITTER_DATE` set to the original commit date.
The three-argument `update-ref` is a compare-and-swap: it refuses to move a branch that changed after
the retention plan was built.

### Removing a worktree

```bash
git -C <repo> worktree prune
git -C <repo> update-ref -d refs/heads/wt/<worktree-dir>
git -C <repo> update-ref -d refs/tachograph/init/<worktree-dir>
git -C <repo> reflog expire --expire=now --all
git -C <repo> gc --prune=now --quiet
```

When no `wt/` branch remains, the whole project store directory is removed instead.

---

## Project repository reads

`internal/gitflow` resolves a worktree with conservative read probes:

```bash
git --no-optional-locks -C <dir> rev-parse --show-toplevel
git --no-optional-locks -C <dir> rev-parse --path-format=absolute --git-common-dir
git --no-optional-locks -C <dir> worktree list --porcelain
```

It reads changes and branch state with:

```bash
git --no-optional-locks -C <dir> status --porcelain=v2 --branch --untracked-files=all -z
git --no-optional-locks -C <dir> diff --cached --name-only -z
git --no-optional-locks -C <dir> diff --cached --numstat -z
git --no-optional-locks -C <dir> ls-files -u -z
git --no-optional-locks -C <dir> ls-files --error-unmatch -- <path>
```

The graph and commit detail use:

```bash
git --no-optional-locks -C <dir> log --format=%H%x00%aI%x00%an%x00%D%x00%s%x00%G?%x00%GS ...
git --no-optional-locks -C <dir> show -s --format=%H%x00%P%x00%aI%x00%an%x00%s%x00%G?%x00%GS%x00%GK%x00%b <hash>
git --no-optional-locks -C <dir> for-each-ref --format=...
git --no-optional-locks -C <dir> rev-list --left-right --count HEAD...@{upstream}
git --no-optional-locks -C <dir> rev-list --count refs/heads/<branch>..refs/heads/<main>
git --no-optional-locks -C <dir> merge-base --is-ancestor <a> <b>
```

The graph is cached under `$XDG_DATA_HOME/tachograph/git/<project-id>-graph-v1.json`; a refresh only
reads refs and prepends commits that appeared after the cached tips. Lane positions are computed for
the returned window. The rail is capped at 12 lanes: additional concurrent lanes are folded into the
rightmost lane and the response sets `compressed`, so a repository with many branches cannot widen
the graph without bound. The inventory pins the main branch and main worktree to the top and orders
the remaining branches and worktrees by the author time of their tip commit, newest first.

The inventory also computes `mainAhead` for every local branch checked out in a worktree, excluding
the main branch itself: the number of commits on the main branch that the branch does not contain.
The Changes tab uses it to enable **from main** and to show the distance banner, so the action is
inert once the branch already contains main.

The Git drawer's reads are refreshed on demand; the drawer never polls them in the background. A
view's **Refresh** repeats the corresponding read, and the top bar re-reads the complete status
document. In addition, the drawer re-reads the complete inventory once when the window regains
focus, so a commit made in a terminal updates the marker and the pull state without a manual
refresh; it does not touch the commit graph. Only **Fetch** changes remote-tracking refs, and it
remains an explicit user action. The home page's Projects refresh runs that fetch once per project
with a configured remote; there is no automatic or background fetch.

The source-state marker uses a shorter probe:

```bash
git --no-optional-locks -C <path> status --porcelain=v2 --branch --untracked-files=normal
```

It is not a second process per marker: `SQUASH_MSG`, `MERGE_HEAD`, `CHERRY_PICK_HEAD`, and the rebase
directories are read directly from the per-worktree Git directory.

The inventory derives two flags from that status. `dirty` is broad: any staged, unstaged, unmerged
or untracked entry. It drives the status marker, the active-project filter, the worktree deletion
force check and push-all eligibility. `modified` is narrow: staged or unstaged changes to tracked
files and unmerged entries. Untracked files alone leave `modified` false. Every pull control gates on
`modified`, matching the engine's target rule; using `dirty` would disable pull for an untracked file
the engine accepts.

---

## Project repository writes

The `gitflow.Manager` runs one mutating operation per project in the background while other
projects remain usable. All local mutations are gated against snapshots; fetch and push only move
refs and stay ungated. The UI shows the running operation on the affected project card and in the
Git drawer, disables only that project's mutation actions, closes mutation dialogs once the request
is accepted, and refreshes from terminal status updates.

### Staging and commits

```bash
git -C <dir> add -- <paths>
git -C <dir> add -A -- .
git -C <dir> reset -q HEAD -- <paths>
git -C <dir> reset -q HEAD -- .
git -C <dir> rm --cached -q -- <paths>      # only when HEAD does not exist yet
git -C <dir> rm --cached -q -r -- .         # only when HEAD does not exist yet
git -C <dir> apply --cached --whitespace=nowarn -
git -C <dir> restore --worktree -- <paths>  # discard unstaged changes
git -C <dir> restore --source=HEAD --staged --worktree -- <paths>
git -C <dir> commit -m "<message>"
git -C <dir> commit --amend -m "<message>" [-S]
```

Whole-worktree **Stage all** and **Unstage all** use one repository-wide command without building
a path list, so staged renames and deletions never leave stale source paths in the argument vector.
Explicit file actions keep the validated path list.

Partial staging sends the generated patch on **stdin**, never as a command-line argument. A patch
fingerprint rejects a selection made against an older diff. Whole-file selections fall back to
`add`/`reset`, which also handles new and deleted files correctly.

An unstaged revert restores only the working tree from the index, so an already staged version stays
staged. A staged revert restores both the index and the working tree from `HEAD`; a staged new file
is removed. Untracked files are refused because there is no index or `HEAD` version to restore.
Revert takes the snapshot gate's write lock like every other worktree mutation.

Ignore appends one validated line to the worktree's root `.gitignore`. The pattern choices are
derived from the repository-relative file path: the anchored exact path, the file name only, the
containing directory, extension wildcards scoped to the directory or the whole repository, and a
directory-name pattern. The API only accepts one of these generated patterns, and an existing
identical line is not duplicated.

Before a mutation, `ensureMutable` checks:

```bash
git -C <dir> ls-files -u -z
git -C <dir> rev-parse --absolute-git-dir
```

The second command locates `SQUASH_MSG`, `MERGE_HEAD`, `CHERRY_PICK_HEAD`, `rebase-merge`, and
`rebase-apply`. A conflict or a pending operation rejects the write and asks the user to finish or
abort it in a terminal. Tachograph never resolves conflicts.

Commit only commits the index. It does not add files implicitly and does not bypass hooks or signing.

### Merge, squash, and combine

```bash
git -C <dir> merge --ff-only <source>
git -C <dir> merge --no-ff <source> -m "<message>"
git -C <dir> merge --squash <source>
git -C <dir> commit -m "<message>"
git -C <dir> merge --abort
git -C <dir> reset --soft <parent>
git -C <dir> commit -m "<message>"
```

Squash and merge take a labeled checkpoint snapshot before touching the target. Pull and combine do
the same. Checkpoint snapshots update the live worktree counters and status broadcast so the project
list stays aligned with the timeline. Fast-forward is unavailable when the target has commits the source does not have. A
conflict is listed; the only in-app action is abort. After a successful merge or squash, the UI
shows a Merge finished alert in the Git drawer that may delete the source branch through the branch
or worktree removal path below; it is a separate operation, requires an explicit choice, and never
touches a remote branch. When the cleanup deletes the worktree an open Changes view is showing, the
view moves to the worktree that received the merge. A worktree removed outside that flow still
falls back to the project's main worktree.

The source is a ref, not a checkout, so the same command brings the main branch into a linked
worktree. The UI offers that direction as **from main** on a worktree row and in the Changes branch
bar: it preselects the worktree as the target and the merge-commit mode. Both entry points are
enabled only while `mainAhead` is non-zero. A squash is meant for a worktree branch into the
main worktree; squashing main into a feature branch would replay the main history as one commit on
that branch. The main branch is excluded from every cleanup offer, so the reverse direction cannot
delete it.

### Sync

```bash
git -C <dir> fetch --all [--prune]
git -C <dir> fetch <remote> --prune
git -C <dir> merge --ff-only <upstream-hash>
git -C <dir> push [-u] <remote> HEAD:refs/heads/<branch>
```

Pull fetches first, classifies ahead/behind, and only fast-forwards. It refuses staged or unstaged
changes to tracked files and unmerged entries, but it allows untracked files: if the incoming change
would overwrite one, Git itself rejects the fast-forward and the operation reports the failure. A
diverged branch stops with a terminal hint. Push never uses `--force`, `--force-with-lease`, or
`--mirror`, and never deletes a remote branch. A non-fast-forward rejection is reported with Git's
captured output. A pre-push hook that exits non-zero is classified as a hook rejection, not as a
non-fast-forward update, even though Git prints `failed to push some refs` for both.

The Changes tab exposes pull, push/publish for the checked-out branch and links the forge's
comparison page, so pulling, publishing and opening a pull request do not require selecting the
branch in the Branches tab. All paths run the same operation with the same rules.

### Tags and cleanup

```bash
git -C <dir> tag [-a] <name> <ref> -m "<message>"
git -C <dir> tag -d <name>
git -C <dir> push <remote> refs/tags/<name>
git -C <dir> worktree remove [--force] <path>
git -C <dir> branch -D <branch>
```

Tag pushes are explicit and never push every tag. Branch and worktree removal use previews and
merged-only checks; a dirty worktree needs an explicit force choice. Remote branches are never
deleted.

---

## Validation and path safety

Git arguments are validated before they reach the CLI.

**Refs.** `validateRefName` rejects empty names, leading `-`, whitespace, control characters, `..`,
`@{`, `\`, `//`, `~`, `^`, `:`, `?`, `*`, `[`, `]`, and leading/trailing slashes or trailing dots.
The name must then resolve to a commit:

```bash
git --no-optional-locks -C <dir> rev-parse --verify --quiet \
  --end-of-options '<ref>^{commit}'
```

A non-hash name is accepted only if it exists under `refs/heads/`, `refs/remotes/`, or `refs/tags/`.
Revision expressions such as `main~3` or `HEAD@{1}` are refused. Tags are additionally checked with
`git check-ref-format refs/tags/<name>`.

**Paths.** Repository-relative paths are cleaned, rejected when absolute or escaping `..`, and passed
after `--`. Diff pathspecs use literal magic (`:(literal)<path>`) so a file named `:foo` or `*.go` is
matched literally. Patch selections are validated against the current patch before they are applied.

**Repository paths.** The HTTP API accepts timeline and revert paths only from the durable history
registry (`recorderForPath`); it cannot be pointed at an arbitrary repository.

---

## Diff rendering

All patches go through `internal/diffview`. Git's unified diff is the fallback:

```bash
git -C <dir> diff --find-renames --unified=1 --no-color \
  --no-ext-diff --no-textconv <from> <to> [-- <paths>]
```

Mode variants:

| Mode | Command |
| --- | --- |
| Commit range | `git diff ... <from> <to>` |
| Working tree vs. ref | `git diff ... <from>` |
| Index vs. HEAD | `git diff --cached ...` |
| Working tree vs. index | `git diff ...` |
| Untracked file | `git diff --no-index ... -- /dev/null <file>` |

`--no-ext-diff` and `--no-textconv` keep the plain fallback deterministic and avoid executing
user-configured diff drivers. `--no-color` keeps the output plain; the UI renders colors itself.

**delta.** Tachograph runs the plain Git diff, trims the result, and pipes it into delta:

```bash
delta --paging=never --line-numbers --no-gitconfig --width=160 \
  --true-color=always --tabs=<n> [theme flags]
```

`--no-gitconfig` and the explicit theme flags make the render deterministic and independent of the
user's Git configuration.

**difftastic.** Difftastic is used as Git's external diff:

```bash
GIT_EXTERNAL_DIFF=<difft> \
DFT_DISPLAY=inline DFT_COLOR=always DFT_WIDTH=160 \
DFT_CONTEXT=1 DFT_SYNTAX_HIGHLIGHT=on \
DFT_BACKGROUND=<light|dark> DFT_TAB_WIDTH=<n> \
git -C <dir> diff --ext-diff ...
```

A failing external renderer is not an error: the renderer falls back to Git's unified diff. Patches
are capped at 256 KiB and file lists at 500 entries.

---

## Revert file writing

Revert does not run `git checkout`, `git restore`, or `git apply`. It reads the snapshot tree and
writes files directly:

```bash
git -C <placeholder> ls-tree -r -l -z <commit> -- <path>
git -C <placeholder> cat-file --batch
```

`ls-tree` supplies the path, type, mode, and blob hash; `cat-file --batch` reads all blobs in one
process. Go then writes the content with a temporary file and `rename`, checks that the parent
resolves inside the worktree, refuses directories, and recreates symlinks as symlinks. This keeps a
partial restore from replacing a good file and avoids invoking a user hook or filter.

---

## Concurrency and locking

| Mechanism | Protected resource | Behavior |
| --- | --- | --- |
| Repository mutex | One history repository | Serializes snapshots, label writes, worktree removal, and compaction. |
| `snapshotgate.Gate` | One worktree | Snapshots take the read lock; mutating Git operations take the write lock. |
| `gitflow.Manager` | One project | Rejects a second mutating operation with `another Git operation is running`. |

Timeouts: two minutes for a Git engine operation, 30 seconds for a snapshot, five seconds for the
source status probe, and 30 seconds for the standalone history CLI. Output is stored in two bounds:
`git.outputPreviewLimit` (default 16 KiB) for the preview in the status document and
`git.outputLimit` (default 256 KiB) for the full output. A failed `git commit` keeps the hook's stdout
in the operation output. Any URL userinfo is redacted before an operation is stored or shown, in both
the preview and the detail.

### Operation output

The status document and SSE stream carry only the bounded preview. The complete captured output is
served only through `GET /api/v1/git/operations/output?id=<operation-id>`, which returns
`{"output": "...", "truncated": true|false}`. The UI renders at most two inline lines and
loads the rest in a details dialog on demand; a failed CLI command reads the detail endpoint for its
error message. The response is 400 without `id` and 404 for an unknown operation.

---

## Credentials and authentication

Credentials stay with Git:

- The user's credential helper is used unchanged.
- SSH agent and SSH configuration are used unchanged.
- `GIT_TERMINAL_PROMPT=0` prevents a hidden password prompt from hanging the app.
- If authentication needs a terminal, the operation fails with Git's message and a hint to run the
  same command in `tachograph shell` or a terminal.
- HTTPS tokens in remote URLs are redacted from stored and displayed output.

Tachograph never fetches, pulls, or pushes on its own. There is no startup fetch and no background
network operation. The home page's Projects refresh and the Git drawer's Fetch buttons are explicit
clicks that start the same fetch operation; none of them runs on a timer.

---

## Why this approach

**Benefits**

- Full compatibility with hooks, signing, credential helpers, SSH, `.gitattributes`, worktree
  metadata, and Jujutsu repositories.
- No second Git implementation whose behavior could diverge from the real one.
- The project repository remains authoritative for the user's history.

**Costs**

- Process startup overhead and output parsing.
- A working Git installation is required.
- Behavior depends on the installed Git version and the user's configuration, which is why
  deterministic flags and machine-readable formats are used throughout.

Tachograph mitigates the cost with batched reads (`cat-file --batch`, `for-each-ref`, `-z` formats),
a persisted graph cache, and a watcher that reduces polling.

---

## Related documentation

- [Recording and history](recording.md): snapshot contents, initialization, retention.
- [Architecture](architecture.md): process model, API, and frontend.
- [ADR 0002](adr/0002-git-workflow-safety.md): Git workflow safety rules.
