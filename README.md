<h1 align="center">Tachograph</h1>

<p align="center"><em>Local snapshot history for every Git worktree.</em></p>

<p align="center">
  <a href="https://go.dev"><img src="https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white" alt="Go 1.27"></a>
  <a href="https://svelte.dev"><img src="https://img.shields.io/badge/Svelte-5-FF3E00?logo=svelte&logoColor=white" alt="Svelte 5"></a>
  <a href="https://git-scm.com"><img src="https://img.shields.io/badge/Git-history%20store-F05032?logo=git&logoColor=white" alt="Git history store"></a>
  <a href="https://github.com/watchexec/watchexec"><img src="https://img.shields.io/badge/watchexec-event--driven-DEA584?logo=rust&logoColor=white" alt="watchexec"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MPL--2.0-blue" alt="MPL-2.0"></a>
  <a href="https://github.com/TheFranconianCoder/tachograph/releases"><img src="https://img.shields.io/github/v/release/TheFranconianCoder/tachograph?include_prereleases&amp;label=release" alt="Release"></a>
  <a href="#why-tachograph"><img src="https://img.shields.io/badge/local--first-loopback%20only-2ea44f" alt="Local-first"></a>
</p>

Tachograph records the states between Git commits for every worktree. Each worktree has its own
timeline, and the snapshots stay out of the project's Git graph.

> **Status:** **v2.3.2: Wails3 desktop release.** Every worktree has a snapshot timeline with a
> file filter, a colored per-file diff, snapshot revert and snapshot labels, recorded by watchexec
> events with an adaptive poll fallback. The project Git drawer adds changes, staging, commits, a
> commit graph, branch comparison, fetch/pull/push, squash merge and tip-commit combine. The
> frontend runs in a native Wails3 window with a system tray; there is no PWA or browser install.
> Release binaries are built for Linux, macOS and Windows, and the desktop app can install newer
> releases in place and restart itself. The architecture and the Git workflow are documented in
> [`docs/`](docs/README.md).

---

## Why Tachograph

Git records commits and leaves the intermediate states of work untracked. Many useful states never
become a commit, for example an abandoned refactor or a file that was overwritten an hour ago. JetBrains
Local History covers this inside the IDE, and `jj` covers it by replacing the workflow. Tachograph
is a desktop, worktree-aware recorder that works alongside the existing Git workflow.

- **Automatic:** no commit discipline is required to be protected.
- **Worktree-aware:** one recorder and one timeline per worktree.
- **Local:** loopback only, no cloud, no telemetry; only explicit Git actions and the update check reach the network.
- **Inspectable:** diffs and per-file history.
- **Restorable:** put a file or a whole worktree back without touching the project's Git history.
- **New worktree setup:** copy local files such as `.env` from the main worktree and run a setup step
  when a new worktree appears.
- **External tools:** it orchestrates `git`, `watchexec`, `delta` and `difftastic` instead of
  reimplementing them.

---

## Installation

Tachograph is installed manually from a GitHub Release. It is a desktop app; no installer or package
manager is required.

Release assets are named as follows:

| Platform | Release asset | Recommended install location |
| --- | --- | --- |
| Linux | `tachograph-linux-amd64` (or `tachograph-linux-arm64`) | `~/.local/bin/tachograph` |
| Windows | `tachograph-windows-amd64.exe` (or `tachograph-windows-arm64.exe`) | `%LOCALAPPDATA%\Programs\Tachograph\Tachograph.exe` |
| macOS | `tachograph-darwin-universal.zip` (contains `Tachograph.app`) | `/Applications/Tachograph.app`, or `~/Applications/Tachograph.app` without admin write access |

### Linux

1. Download `tachograph-linux-<arch>` and place it at `~/.local/bin/tachograph` (ensure `~/.local/bin` is on `PATH`, or use `/usr/local/bin/tachograph`).
2. `chmod +x ~/.local/bin/tachograph` and run `tachograph` once.
3. The tray start writes the desktop entry and icon under `~/.local/share/` and applies autostart according to `config.yaml`. The first run opens the GUI and writes the default config.
4. Verify the download with `sha256sum -c SHA256SUMS` before installing.

When started from an interactive terminal, `tachograph` detaches the tray supervisor into its own session and returns the prompt immediately; logs go to `~/.local/state/tachograph/tachograph.log`. Use `tachograph --foreground` to keep the tray attached to the terminal for debugging. Desktop/autostart launches are never detached again.

### Windows

1. Download `tachograph-windows-<arch>.exe` and place it at `%LOCALAPPDATA%\Programs\Tachograph\Tachograph.exe` (create the folder if needed).
2. Run it once. The `.exe` already has the icon and manifest embedded, and sets the AppUserModelID for taskbar grouping.
3. Pin the running GUI window to the taskbar if desired. Autostart uses the same executable path.
4. Avoid installing into `%ProgramFiles%` unless you run with elevated permissions.

### macOS

1. Download `tachograph-darwin-universal.zip`, unzip it, and move `Tachograph.app` to `/Applications` (or `~/Applications` if you do not have write permission there).
2. Launch `Tachograph.app` once. The first run opens the GUI; the tray process runs as an accessory app and only the GUI child gets a Dock icon.
3. Release builds are ad-hoc signed locally; distribution outside your own machine still needs Apple code signing and notarization to avoid Gatekeeper warnings.
4. Verify the download with `shasum -a 256 -c SHA256SUMS` before installing.

If you move an installed binary or `.app` after the first run, launch it once from the new location so the Linux desktop entry, autostart entry, and Windows Run key are refreshed.

### Uninstalling

Quit Tachograph from the tray menu first. Remove the platform integration and the installed binary as shown below; the lines for the config, history and state directories are optional and reset Tachograph completely. If you use custom `XDG_*` directories, adjust the paths accordingly.

#### Linux

```bash
rm -f "${XDG_CONFIG_HOME:-$HOME/.config}/autostart/io.github.thefranconiancoder.tachograph.desktop"
rm -f "${XDG_DATA_HOME:-$HOME/.local/share}/applications/io.github.thefranconiancoder.tachograph.desktop"
rm -f "${XDG_DATA_HOME:-$HOME/.local/share}/icons/hicolor/512x512/apps/io.github.thefranconiancoder.tachograph.png"
rm -f "$HOME/.local/bin/tachograph"
# Optional: config, history and state
rm -rf "${XDG_CONFIG_HOME:-$HOME/.config}/tachograph"
rm -rf "${XDG_DATA_HOME:-$HOME/.local/share}/tachograph"
rm -rf "${XDG_STATE_HOME:-$HOME/.local/state}/tachograph"
```

Adjust the binary path if you installed Tachograph to `/usr/local/bin/tachograph` or another location.

#### Windows

```bat
reg delete "HKCU\Software\Microsoft\Windows\CurrentVersion\Run" /v Tachograph /f
rmdir /s /q "%LOCALAPPDATA%\Programs\Tachograph"
rem Optional: config, history and state
rmdir /s /q "%APPDATA%\tachograph"
rmdir /s /q "%LOCALAPPDATA%\tachograph"
rmdir /s /q "%USERPROFILE%\.local\share\tachograph"
```

If the GUI was pinned to the taskbar, unpin it manually before removing the installation.

#### macOS

```bash
launchctl unload -w "$HOME/Library/LaunchAgents/dev.tachograph.tray.plist"
rm -f "$HOME/Library/LaunchAgents/dev.tachograph.tray.plist"
rm -rf /Applications/Tachograph.app
# Optional: config, history and state
rm -rf "$HOME/Library/Application Support/tachograph"
rm -rf "$HOME/.local/share/tachograph"
rm -rf "$HOME/.local/state/tachograph"
```

Use `~/Applications/Tachograph.app` instead when Tachograph was installed there.

### Self updates

Tachograph checks GitHub Releases every 6 hours when `checkForUpdates` is enabled, and **Check now**
in Settings runs the lookup immediately. Choosing **Install** downloads the asset matching the
running platform, verifies it against `SHA256SUMS`, replaces the binary or `Tachograph.app` bundle in
place, and restarts Tachograph with the tray. For macOS the asset is the `.zip` with `Tachograph.app`
as its single top-level entry; for Windows the raw `.exe` is updated in place. The installed binary
or app bundle must remain writable by the user.

A successful update closes the tray supervisor before the helper swaps the binary and relaunches
Tachograph, and the new tray reopens the GUI that started the update.

### Publishing a release

Build the release artifacts with `task package:linux`, `task build:windows`, and `task package:macos:zip` (repeat the Linux and Windows tasks with `GOARCH=arm64` for the arm64 assets), then run `task release:checksums`. Upload the files from `bin/` to the GitHub release for tag `v<VERSION>`:

- `tachograph-linux-amd64` / `tachograph-linux-arm64`
- `tachograph-windows-amd64.exe` / `tachograph-windows-arm64.exe`
- `tachograph-darwin-universal.zip`
- `SHA256SUMS`

The macOS asset is a zip with `Tachograph.app` as its single top-level entry; the Windows `.exe`
has its icon and manifest embedded. The `VERSION` task variable is stamped into the binary and the
macOS bundle; keep it aligned with the release tag without the `v` prefix.

## Build from source

### Requirements

- Go 1.27+
- Node 26+ and pnpm 11+
- The Wails3 CLI (`wails3`)
- `watchexec` is optional: when it is installed (PATH or a mise installation) it becomes the primary trigger; without it the app polls. Set `watcher.engine` to force one path.
- [delta](https://github.com/dandavison/delta) and [difftastic](https://github.com/difftastic.wilfred.me.uk) (`difft`) are optional and improve the snapshot diff. Delta adds syntax highlighting and line numbers, while difftastic shows structural changes. Their ANSI colors are preserved, and the renderer follows the UI's light/dark theme. Both are detected in PATH or a mise installation; `diff.tool` selects `auto` (delta, then difftastic), `git`, `delta` or `difft`, and `diff.path` points at a specific binary. Without them, the timeline shows Git's unified diff. Tabs render as four spaces by default; `diff.tabWidth` changes that for all three renderers.
- Quality and workflow tools are pinned in `mise.toml`: Go, Node, pnpm, Task, `difftastic`, `watchexec`, `delta`, `gofumpt`, `golangci-lint`, `syft`, `grype`, `grant`, and `lefthook`. Run `mise install` once to provision them.

### Build and run

```bash
task generate:bindings  # regenerate web/bindings from the Go services
task build             # generates bindings, builds frontend, then bin/tachograph with production,purego,nofakecgo
./bin/tachograph       # tray mode; wakes a running tray or starts according to the config
./bin/tachograph --gui
task package:linux     # bin/tachograph-linux-amd64 (override with GOARCH=arm64)
task build:windows     # bin/tachograph-windows-amd64.exe with embedded icon + manifest (override with GOARCH=arm64)
task package:macos:zip # bin/Tachograph.app + bin/tachograph-darwin-universal.zip
task release:checksums # bin/SHA256SUMS for the release artifacts in bin/
```

Windows embedding uses a temporary `.syso` generated during `build:windows`; it is linked into the `.exe` and not distributed separately. `package:macos:zip` writes `Info.plist` and `icons.icns` into `Tachograph.app` and archives that single top-level bundle.

`nofakecgo` prevents a duplicate `_cgo_init` link error on macOS, where `gogpu/systray` uses `goffi`'s fakecgo runtime alongside Wails' purego runtime.

Without Task installed:

```bash
cd web && pnpm install && pnpm build && cd ..
CGO_ENABLED=0 go build -tags "production,purego,nofakecgo" -trimpath -buildvcs=false \
  -ldflags="-w -s -X github.com/TheFranconianCoder/tachograph/internal/version.Version=2.3.2" -o bin/tachograph ./cmd/tachograph
```

`task audit` builds a CycloneDX SBOM with `syft`, scans it with `grype` (configured in
`.grype.yaml`; fails on high and critical findings) and checks dependency licenses against
`.grant.yaml` with `grant`. `task hooks` installs the pre-commit hook that runs the audit when
`go.mod` or `go.sum` changes, formats and lints Go files, and type-checks the web app.

### Development with hot reload

```bash
wails3 dev
# or: task dev
```

`wails3 dev` uses `build/config.yml`, builds `bin/tachograph` without the `production` tag so the Wails dev asset proxy talks to the Vite dev server, and runs the GUI directly (`bin/tachograph --gui --port 19211`). Frontend changes hot-reload through Vite; Go changes rebuild and restart the GUI. The official `wails3` CLI (v3.2.0) defaults to CGO on Linux/macOS, so `mise.toml` sets `WAILS_PUREGO=1` to opt into the purego backend and have `wails3 build/package/dev` inject the `purego` build tag; `CGO_ENABLED=0` keeps direct `go build`/`go test` commands CGO-free as well (those still need the explicit `purego` tag, which the Taskfile passes). Production builds pin `github:TheFranconianCoder/tool-roll#v0.7.0`; Vite `serve` aliases the sibling `../tool-roll` checkout so local Tool Roll changes are picked up immediately during development. Run `task build` to restore the production binary afterwards.

The headless/CLI control service listens on `127.0.0.1:9211` when requested or running alongside
the desktop window:

```bash
tachograph status
tachograph open             # open or focus the running Wails window
tachograph app              # start the tray supervisor and Wails window
tachograph app --no-open    # start in the tray without showing the window
tachograph app --foreground # keep the tray attached to the terminal
tachograph app --headless   # control service only, no desktop window
```

Started from an interactive terminal, `tachograph` detaches the tray supervisor into its own session
and returns the prompt immediately; logs go to `~/.local/state/tachograph/tachograph.log`. Use
`--foreground` to keep it attached for debugging. A later launch asks the running tray over its
per-user IPC endpoint to open or focus the GUI.

Open the desktop window, add a root such as `~/Code`, and press **Scan now**. The Wails frontend
receives status updates over the `tachograph:status` event; no browser or PWA is used. Opening the
window shows a small loading indicator until the first status snapshot arrives.

**Start at login** is available in the Settings dialog. Tachograph checks the entry on
every start and refreshes it if the executable or arguments changed; disabling removes it. The
login command is `tachograph app --no-open`, so autostart never opens the window; the app stays in
the tray. Failures are logged and never block the app.

```text
Linux    ~/.config/autostart/io.github.thefranconiancoder.tachograph.desktop
macOS    ~/Library/LaunchAgents/dev.tachograph.tray.plist
Windows  HKCU\Software\Microsoft\Windows\CurrentVersion\Run\Tachograph
```

### Worktree shell

`tachograph shell` opens a subshell in a linked worktree of the current project. Run it from the
**root (main) worktree**: it offers only that project's child worktrees. Started from a linked
worktree it exits with the root path, and outside a managed directory it exits with an error
instead of showing a picker. Without an argument it shows a small picker; with one it matches a
path (including a subdirectory of a worktree), `project/worktree`, a directory name or a branch.
Ambiguous queries open the picker with the query as the filter.

```bash
tachograph shell
tachograph shell thought-keeper--feature-x
tachograph shell feature/login
```

The shell starts in the worktree and exports `TACHOGRAPH_PROJECT`, `TACHOGRAPH_WORKTREE`,
`TACHOGRAPH_WORKTREE_ID`, `TACHOGRAPH_BRANCH`, `TACHOGRAPH_MAIN_WORKTREE` and
`TACHOGRAPH_HISTORY_REPO`. It uses `$SHELL` (`%COMSPEC%` on Windows) and requires the running app.
Before the shell starts it prints a boxed context block (project, worktree, branch and path) to
stderr, with color when the terminal supports it. The parent shell's directory is unchanged; `exit`
returns to it.

### Discovery and roots

Tachograph starts from the existing history stores, so previously recorded projects appear
immediately even when no root is configured. Known stores are read directly from their
per-worktree `config.worktree`; no git process is spawned for them. A root scan only adds new
projects: it walks each root for Git repositories, resolves every worktree with `git worktree list`,
ensures its history store and runs the lifecycle actions for worktrees without a setup marker.

**Linked worktrees register automatically.** Tachograph watches the linked-worktree metadata under
each project's common Git directory (every two seconds, debounced), so a `git worktree add` anywhere
appears within a few seconds, even outside the configured roots, and gets its copy rules applied
immediately. Removing a worktree cleans up its placeholder and snapshot branch just as quickly. The
two-minute root scan remains the fallback and is still what discovers brand-new projects.

Projects whose main repository lives outside every root can be reached with **worktree patterns**:
absolute globs or `~/` paths such as `~/worktrees/*`. Every match that is a Git worktree (or
repository) is inspected and merged into the project list. Patterns are editable in the Roots card.

```text
GET    /api/v1/patterns
POST   /api/v1/patterns    {"pattern": "~/worktrees/*"}
DELETE /api/v1/patterns    {"pattern": "~/worktrees/*"}
```

Each worktree row has a copy button for the **real worktree path**; the directory name alone is
shown in the table to keep it narrow.

```bash
curl -X POST http://127.0.0.1:9211/api/v1/roots \
  -H 'content-type: application/json' -d '{"path":"/home/seba/Code"}'
curl -X POST http://127.0.0.1:9211/api/v1/scan
curl http://127.0.0.1:9211/api/v1/projects
```

`GET /api/v1/status` includes lifecycle, roots, projects, worktrees, scan state and errors.
`POST /api/v1/quit` shuts the service down gracefully.

Removing a root uses `DELETE /api/v1/roots` with the same `{"path": ...}` body. The project payload honors the persisted
Active only filter; `PUT /api/v1/projects/active-only` with `{"enabled": true}` or `false` changes it.
The status payload also carries an unfiltered worktree index, so a timeline deep link can still
resolve projects the filter hides.

### Worktree setup

The **Worktree setup** card controls which local files are copied from the main worktree into every
new worktree. The defaults are `.env`, `.env.local` and `.env.*.local`; patterns are relative and
support `*`, `?` and `[]` globs. A pattern without a match is skipped, existing files are preserved
unless **Overwrite existing files** is enabled, and every copied path is excluded from the history
store.

**Save** changes the rules for worktrees discovered from then on. **Apply to existing** in the card,
or `tachograph apply` from the root worktree, copies missing files into the registered worktrees
(copy actions only; setup commands are not re-run). The CLI applies to the child worktrees of the
current project and must run from the root worktree; from a linked worktree it exits with the root
path. Run commands such as `task setup` stay in `config.yaml`.

```bash
cd ~/Code/thought-keeper   # the root worktree
tachograph apply
```

A repository can add its own copy rules in `.tachograph.yaml` in the **main worktree**. The file
applies to every worktree of the project and is read in addition to the global
`worktrees.on_create` list:

```yaml
# .tachograph.yaml
copy:
  - .env.production
  - config/*.yaml
  - path: secrets/required.key
    optional: false
  - path: generated/config.yaml
    overwrite: true
```

Entries are optional by default, so a missing source is skipped; `optional: false` makes one
required. A project entry replaces a global entry with the same path, so a repository can change the
`overwrite` or `optional` flag. Only copies are allowed here; `run` commands stay in the global
config. The file is meant to be committed with the project. **Apply to existing** also applies the
project rules.

```text
GET  /api/v1/lifecycle
PUT  /api/v1/lifecycle          {"copy": [".env", "config/*.yaml"], "overwrite": false}
POST /api/v1/lifecycle/apply
```

### Recording

`watchexec` is the primary trigger. One process per **project** watches all of its worktrees and
emits event batches after `watcher.debounceMs` (default `1500`); each batch triggers a snapshot in the
affected worktree's `wt/...` branch. Grouping keeps the process count low: the event payload carries
absolute paths, and the manager maps each path to its worktree.

Polling runs as the fallback and as a liveness check: an active worktree polls every
`watcher.pollIntervalMs` (default `10000`), an idle one backs off to
`watcher.pollIntervalMaxMs` (default `120000`). A live watcher keeps the poll interval at the
maximum.

Quiet projects hibernate: after `watcher.hibernateAfterMs` (default `300000`, `0` disables) without a
snapshot, the watcher process stops and the project stays on the max poll. The next poll that finds a
change writes the snapshot and starts the watcher again. A revert is handled like that change even
though it bypasses the watcher: it triggers the snapshot and wakes a hibernated watcher immediately.
An idle worktree row also has a small play button that wakes the project's watcher and triggers an
immediate snapshot attempt for every worktree in the project; unchanged worktrees record nothing.
At app start only projects with recent activity get a watcher immediately; the last activity comes from
`$XDG_STATE_HOME/tachograph/activity.json`, or from the newest snapshot in the history store when the
state file does not exist yet. A startup grace of the same length keeps those watchers open for up to
five minutes.

The status card shows `Recording: on`, the trigger engine (`watchexec` or `poll`), the diff renderer
(`delta`, `difftastic` or `git diff`), total snapshots and the last snapshot time. A three-part strip
summarizes the recorder state of all worktrees: **watching**, **polling** and **idle**. Every worktree row shows its state (`watching`, `polling`, `idle`,
`paused`, `error`), `N snap` / `N snaps`, the snapshot age and, for linked worktrees, the cumulative
`+/-` diffstats. Hovering the state uses the Tool Roll tooltip style and explains that state:
watchexec watching, active polling with its interval, hibernated idle polling, paused recording or
the snapshot error. Snapshot counts, ages and diffstats carry no tooltip. Linked worktrees show the
cumulative added and deleted lines since initialization; the main worktree stays
without diffstats. The newest diffstats per worktree are persisted in
`$XDG_STATE_HOME/tachograph/activity.json` and restored on startup.

A small dot at the left edge of the project header and of every worktree row marks a **dirty** source
worktree: `git status` reports uncommitted or untracked, non-ignored changes against `HEAD`. The
marker reflects the working checkout instead of the snapshot store; it refreshes every few seconds
while the UI is connected.

Next to the history-repository button in the project header, a compact `↑N ↓M` badge shows how many
commits the main worktree is ahead of (to push) or behind (to pull) its configured upstream. The
badge only appears when at least one count is non-zero. The numbers compare against the local
remote-tracking refs, so they match the last fetch; Tachograph never fetches by itself.

The desktop UI is live: the Wails event `tachograph:status` delivers a complete status document
on connect and after every change, and the status card shows the live connection state. The
Wails window is frameless and uses Tool Roll's window controls; closing it ends the GUI child
process while recording continues in the tray supervisor, and reopening it starts a fresh window.
A maximized window reopens maximized; the window size and position are not persisted.
No browser, PWA manifest or SSE stream is involved.

The interface follows the shared Tool Roll design system: warm paper in light, graphite in dark, one
functional accent and semantic colours only for states. Tool Roll's `AppLayout` is the shell: the
framed main area, topbar brand, built-in Settings and theme actions, scrolling
and scroll-to-top button all come from it. An available update is marked by an accent dot on the
Settings icon in the topbar. Inter and Fira Code are loaded as self-hosted web fonts
through Tool Roll's bundled `@fontsource` dependencies, so UI text, paths, metadata and diff panes keep the same faces on every platform. The
theme starts at `auto` (follow the OS); the theme button in the topbar cycles auto → light → dark
and stores the choice (the Settings dialog exposes the same selector). Every hint uses Tool Roll tokens with one fixed, inverted
panel above all overlays, shown after a short hover delay, immediately on keyboard focus, and
dismissed by pointer, scroll, resize, click or Escape.

Deleted worktrees are removed on the next scan: the placeholder, its snapshot branch, its last-active
timestamp and its diffstats disappear. When it was the project's last worktree, the whole project
store (the shared history repository) is removed too. A stale `git worktree list` entry (shown as
`prunable` by Git) is ignored.
Recreating a worktree at the same path starts a fresh history. The full snapshot, initialization and
retention pipeline is documented in [Recording and history](docs/recording.md).

### Compaction & retention

Every snapshot is a commit on the worktree's `wt/...` branch; Git deduplicates unchanged content and
packs the rest. A background job additionally thins old snapshots:

- every snapshot for `keepAllFor` (24 h)
- one per hour up to `hourlyFor` (7 days)
- one per day up to `dailyFor` (30 days)
- one per week up to `maxAge` (90 days); `0` keeps the weekly tier forever
- the newest `keepMinimum` (50) commits are always kept, and the tip is never dropped
- the hidden initialization prefix of a linked worktree (base root through the recorded baseline)
  is immutable: retention only thins the visible snapshots above it

With `archive: true` the state immediately before the retained window becomes an `archive:` root
commit, so the old state survives even though its intermediate snapshots do not. The archive root is
parented on the initialization baseline, never on the emptied base root. A rewrite reuses the
original trees and commit dates, so the tip tree, and therefore the next snapshot, is unchanged.
`autoGc` then expires the reflog and prunes the dropped objects. The job runs one minute after start
and then every `interval`.

### Timeline

Every worktree has a timeline from its history branch. The log icon on a worktree row opens a drawer
with the snapshots newest first, a relative file filter and pagination. Selecting a snapshot shows
the changed files in a collapsible column left of the patch; `base:` and `archive:` roots are
labelled. The patch fills the remaining height and scrolls on its own. **Select all** combines
every visible snapshot into one worktree diff and keeps following new snapshots while the drawer is
open. The newest page refreshes in place when a status event reports a new snapshot; the diff keeps its scroll
position while the selection stays the same, and only a different snapshot or file selection scrolls
back to the top. The drawer title shows the project, a branch chip that opens that worktree's Changes
view, and the worktree path after a separator.

A new linked worktree starts with a hidden initialization window. While the checkout or setup is
still settling, snapshots that only add files stay part of the hidden source copy; the recorder
checks for a quiet period after each one, ends the window at the first tracked edit, and records the
baseline in `refs/tachograph/init/<worktree>`. The main worktree keeps its complete history. Stores
created before this marker existed use a read-time fallback over the leading addition-only snapshots,
so an initialization that was split over multiple snapshots stays hidden there too. An `archive:`
root is a retained historical state, never an initialization marker, so a compaction cannot hide
visible snapshots below it.

```text
GET  /api/v1/timeline?path=<worktree>&limit=50&offset=0&file=<relative path>
GET  /api/v1/snapshot?path=<worktree>&hash=<commit>&file=<relative path>
GET  /api/v1/range?path=<worktree>&from=<older>&to=<newer>&file=<relative path>
GET  /api/v1/worktree-diff?path=<worktree>&file=<relative path>
PUT  /api/v1/snapshot/label  {"path": "...", "hash": "...", "label": "before refactor"}
POST /api/v1/revert    {"path": "...", "from": "...", "to": "..."}
```

The list contains only the relative time and the short hash; the snapshot itself is shown in the
detail pane, where the diff renderer (`delta`, `difftastic` or `git diff`) is labelled. Every scroll
container reserves its gutter, so a scrollbar appearing, or the drawer locking the page, never shifts
the layout.

Every view has an addressable URL:

```text
/timeline/<worktree-id>                        open the timeline
/timeline/<worktree-id>/<commit>               select one snapshot
/timeline/<worktree-id>/<commit>?file=<path>   select one file's diff
/timeline/<worktree-id>/<newer>?from=<older>   compare a snapshot range
/timeline/<worktree-id>?filter=<text>          apply the global file filter
/timeline/<worktree-id>?detailFilter=<text>    filter the snapshot file list
```

The worktree ID is the stable 12-character ID from the status API. Selecting a snapshot pushes a
history entry, so browser back/forward walks the timeline, and a deep link survives a reload (the
server falls back to the single-page app for unknown paths). Clicking a changed file narrows the
diff to that file. The funnel icon at the right edge of a file row fills **Filter by file** with that
path and applies it immediately, so the timeline lists only the snapshots that touched the file.
The filter matches a path or file-name substring. A second filter above the snapshot file list
narrows that list and highlights every matching path. The global filter is the base for the detail
list: only files that match it are shown, a note states the remaining count, and the detail filter
then narrows within that set. **Shift-, Ctrl- or Cmd-click** selects
multiple files; both the diff and the
revert then apply to the selection. The complete file list stays visible and "All files" shows the
full patch. **Shift-click** a second snapshot to compare the contiguous range: the patch spans from the parent
of the older selection to the newer one, so the oldest selected change is included. The range bar
shows the count and both endpoints; "Single snapshot" collapses it again. If a link points at a
worktree that no longer exists, the UI says so instead of failing silently.

Every snapshot can carry a short label (up to 120 characters): click **Add label** (or the existing
label chip) in the detail head and save. Labels appear as a chip and in the row tooltip, and they are
kept in `labels.json` inside the project store. Compaction remaps labels onto rewritten commits and
drops the labels of snapshots that no longer exist.

Select one snapshot or a range and press **Revert** in the detail pane. With a file selection, only
those files are reverted; without one, all files changed in the snapshot or range are reverted. The
reverse of the selected change is written into the worktree: changed and deleted files are restored
from the parent of the oldest selected snapshot, and files added in the selection are removed. Files
outside the selection are kept, submodules are skipped, and a snapshot is triggered immediately to
record the revert.
The diff is capped at 500 files and 256 KiB. The timeline read path, diff renderers and revert
mechanics are described in [Recording and history](docs/recording.md#timeline).

Projects are listed in one column, newest change first. The filter above the list narrows by project
name, path, branch or state. The **Active only** toggle keeps projects with uncommitted changes,
upstream differences, or at least one linked worktree besides the main checkout. The service stores
the choice as `ui.activeOnly` and applies it before the status payload is sent, so inactive projects
never reach the project list. Inside a project the **project header is the main worktree**: it carries the main branch, snapshot age,
timeline button and recorder state.
Only the linked worktrees follow as rows, alphabetically by directory name. The dot at the left edge
marks a dirty source worktree (uncommitted changes against `HEAD`). The dot at the end of every
worktree row is the lifecycle signal: green = setup actions applied, red = setup failed, hollow = no
lifecycle actions recorded (hover shows the details).

Two copy buttons keep the paths reachable:

- **Project header (layers icon):** the history repository, `history/<project>/repo`.
- **Project header and every worktree row (copy icon):** the real project worktree path. The clock
  icon next to it opens that worktree's timeline.

```bash
curl -X POST http://127.0.0.1:9211/api/v1/recording/pause
curl -X POST http://127.0.0.1:9211/api/v1/recording/resume
curl -X POST http://127.0.0.1:9211/api/v1/recording/poll
curl -X POST http://127.0.0.1:9211/api/v1/worktrees/activate -H 'Content-Type: application/json' -d '{"path":"/path/to/worktree"}'
```

`watchexec` is auto-detected (PATH, then a mise installation). Force it with `watcher.engine:
watchexec` or disable it with `watcher.engine: poll`; `watcher.watchexecPath` points at a specific
binary.

For debugging, durable writing git commands (`commit`, `config`, `worktree add`, ...) are logged when
the app or the history CLI runs with `--debug`. No-op staging, reads and diffs stay silent:

```bash
task run:debug
# or
go run ./cmd/tachograph app --debug
```

### Git changes, history and compare

The project header has a **history** icon for the project graph and a separate **branches** icon for
the Branches tab. Every worktree row has the same branches icon: it opens the Branches tab with that
row's branch focused and highlighted, so its merge and delete actions are immediately at hand. The
`↑N ↓M` sync badge is also a button and opens the same drawer on the Branches
tab for that worktree. A linked worktree shows the
same badge when its branch is ahead or behind. Conflict, squash, merge, rebase and cherry-pick state
appears as a small lamp on the worktree row. Drawer titles show a path inline after a separator
instead of hiding it in a tooltip: the Git and Compare drawers name the common Git directory, and
the Timeline drawer names the worktree path.

**Changes** lists staged, unstaged and untracked files, renders a per-file diff through the same
renderer as the timeline, and stages or unstages explicit files. The fixed list toolbar keeps
**Stage all**, **Unstage all** and **Refresh** outside the scrolling file list. **Stage all** stages
the whole worktree with one `git add -A -- .`, including untracked files and excluding ignored
ones; **Unstage all** resets the whole index. Every tracked row also offers
**Revert**: an unstaged revert restores the working tree from the index, while a staged revert
restores the index and working tree from HEAD. Untracked rows offer **Ignore** instead; it opens a
pattern picker with the anchored absolute path, the file name only, the directory only, and derived
extension or directory wildcards, then appends the chosen line to the root `.gitignore`. For modified
files the diff header
opens a line selection view: whole hunks or individual added and deleted lines can be staged or
unstaged, while the patch only touches the index. A fingerprint rejects a selection made against an
older patch, and hunks around a missing final newline must be selected as a whole. New, deleted,
renamed and binary files keep the whole-file action. A filter above the list matches a full path or
file-name substring and highlights the match in every group. The change sidebar is wide
enough for commit messages of roughly 80 columns and collapses to give the diff the full width. The
patch fills the remaining height; the outer pane never scrolls. The commit form only commits the
index; it never adds files implicitly and never bypasses hooks or signing. The message field grows
to eight lines. If the patch is truncated, a warning chip in the diff header next to the diff tool
says so, without using an extra row. A known secret path (`.env`, `*.pem`, `id_rsa`, ...) is
highlighted before staging. A permanent, non-dismissible banner above the panes warns while the root
`.gitignore` is missing, a known secret path is staged, or a staged file is binary. It names the
reason and every affected path, stays visible when the sidebar is collapsed, and clears only when
the underlying state changes. When the main branch has commits the checked-out branch does not
contain, a second banner names how far main is ahead and offers **from main**, the same reverse
merge as on a worktree row. The action is disabled while main has nothing new, so it only serves
as a before-push check. A pending squash blocks stage, unstage
and commit and offers only **Abort squash**; conflict resolution belongs to the terminal.

Every Git view refreshes on demand. **Refresh** in Changes reloads the file list and the branch
state; in History it reloads the graph, the open commit and the branches; in Branches it reloads
branches, worktrees and tags; in Compare it reloads the refs and the open commit. Refreshes and
fetches replace the graph, lists and diffs in place: the rendered content stays visible and keeps its
scroll position until the new payload arrives. **Fetch** stays a
separate, explicit action in Changes, History and Branches, because it is the only operation that
reconciles remote-tracking refs. The top bar's refresh re-reads the complete status document from
the local service. The Projects section's **Refresh** does the same and then starts one fetch per
project with a configured remote, so the ahead/behind counts on the home page reflect the remote
after the operation ends. Remote reconciliation is never automatic.

**History** is the complete project graph over all refs, including remote-tracking branches and tags,
with lanes and ref chips. The rail is capped at 12 lanes: when more branches are active at once, the
extra lanes share the rightmost lane and a `lanes compressed` chip in the pane header explains why,
so a project with many branches cannot widen the graph without limit. A branch chip is a link:
clicking it opens the Branches tab and highlights that branch, whose merge and delete actions are
right there. Selecting a commit shrinks the graph to a compact rail that keeps the row heights and
lane colors, showing only the short hash and signature, and shows the commit's subject, author,
parent and full message body next to the changed files and patch. Clicking the
selected hash again, or the close icon in the detail header, deselects it and restores the full
graph. The opened commit is always the comparison base; Ctrl/Cmd-click one other commit to mark it
as head, then compare both from the header. The `BASE` and `HEAD` labels are overlays, so marking a
commit never changes a row height or moves the list. Both selections are stored in the URL, so they
survive the round trip through Compare, tab switches and reloads. All view selections and file
filters are URL state: `file`/`staged`/`filter` in Changes, `commit`/`headCommit`/`detailFile`/
`detailFilter`/`combineMode`/`combine` in History, `branch` in Branches,
`base`/`head`/`mode`/`file`/`detailFile`/`filter`/`detailFilter` in Compare, and
`file`/`from`/`all`/`filter`/`detailFilter` in Timeline. Reload,
back/forward, navigation and shared links restore them. The commit sidebar lists the tags
that point at the commit; each tag can be deleted locally or, with an explicit remote choice, on the
remote as well. Its file list has the same substring filter and highlight as Changes. The file
column is as wide as in
Changes, sits left of the patch and collapses when the patch needs more room; the patch fills the
pane height. The detail offers **Compare from here** for the base or head. The copy button on the
commit hash writes a deep link such as
`/git/<project-id>?tab=history&commit=<hash>`. A stash tip, its direct index/untracked parents and a
direct jj keep ref are marked as deletable when no branch, remote branch or tag contains them;
**Delete orphaned commit** drops the owning stash entry or keep ref. Commits reachable from a branch
or tag, and ancestors of a kept commit, are refused. In a Jujutsu repository, deleting a keep ref
means jj may no longer be able to recover that commit. A selected commit can also be tagged as a
lightweight or annotated tag; the tag can be pushed immediately. The Branches tab lists existing tags
with a push action, and tag pushes never force or push every tag implicitly. It pins the main branch
to the top and orders the remaining branches and worktrees by the newest tip commit, so the most
recently changed row comes first; rows highlight on hover. Branch and worktree rows reserve fixed
action columns so the buttons stay aligned.

The trash action next to a non-main local branch deletes it. A branch with a worktree gets a
confirmation that removes the worktree directory and then its local branch; a dirty worktree needs an
explicit force choice, and the dialog names how many branch commits are not in the main branch. The
history placeholder and snapshot branch are removed with the worktree, while remote branches are
never touched. A branch without a worktree uses the safe merged-only path: an unmerged branch is
blocked behind a separate danger choice that names the commits. The main branch, remote-tracking
branches and the currently checked-out branch cannot be deleted from this action.

**Compare** takes any local or remote ref as base and head. `Feature` diffs the merge base to the
head; `Both` diffs base to head. Base, head and the mode switch live in the drawer header, as on the
Branches tab, so the content keeps the full height. A History commit comparison opens in `Both`
mode with the opened commit as base. A commit used as base or head stays visible in its selector as
a short hash marked `commit`; commits are not listed as options. `head=@WORKTREE` compares against
the current working tree, including uncommitted tracked changes, which makes it useful before a
commit. The file list sits left of the patch, is as wide as in Changes and collapses; a selected
commit reuses the History layout with a collapsible detail column. Both file lists have their own
substring filter and highlight matching paths. The back button returns to the
exact Git view and selection that opened the comparison; a shared link without that context falls
back to History with the commit sides selected. The branch base/head pair and the History
opened-commit/HEAD pair are URL-backed, so they also survive tab switches and reloads. The header copy
button writes the current comparison as
`/compare/<project-id>?base=...&head=...&file=...&mode=both&filter=...&detailFilter=...`. When the
head is a local branch on a known forge, the comparison also links out to the
GitHub/GitLab/Bitbucket/Forgejo pull or merge request page.

```text
GET  /api/v1/git?project=<project-id>
GET  /api/v1/git/graph?project=<project-id>&limit=200&skip=0
GET  /api/v1/git/compare?project=<project-id>&base=<ref>&head=<ref>&mode=feature|both&file=<path>
GET  /api/v1/git/commit?project=<project-id>&hash=<commit>&file=<path>
POST /api/v1/git/commit/delete  {"path": "<worktree>", "hash": "<commit>"}
POST /api/v1/git/tag            {"path": "...", "name": "v1.2.3", "ref": "<commit>", "message": "...", "annotated": true, "push": false, "remote": "origin"}
POST /api/v1/git/tag/push       {"path": "...", "name": "v1.2.3", "remote": "origin"}
GET  /api/v1/git/push-all?project=<project-id>
POST /api/v1/git/push-all       {"project": "<project-id>", "paths": ["<worktree>", "..."]}
GET  /api/v1/git/patch?path=<worktree>&file=<path>&staged=true|false
POST /api/v1/git/patch          {"path": "...", "file": "...", "staged": false, "fingerprint": "...", "hunks": [{"hunk": 0, "lines": [1, 2]}]}
GET  /api/v1/git/worktree/delete?path=<worktree>
POST /api/v1/git/worktree/delete {"path": "<worktree>", "force": false}
GET  /api/v1/git/branch/delete?project=<project-id>&branch=<name>
POST /api/v1/git/branch/delete  {"project": "<project-id>", "branch": "<name>", "commit": "<hash>", "force": false}
```

[Git integration](docs/git-integration.md) documents the exact commands behind these endpoints, the
ref and path validation, the diff renderers, and the locking rules.

### Sync, merge and rewrite operations

**Fetch** runs `git fetch --all` and prunes stale remote-tracking refs by default. Removed refs are
reported in the operation strip and summarized in the Branches header. The home page's Projects
**Refresh** starts one such fetch per project with a configured remote, so the project list
reconciles remote refs without opening the Git drawer. It is an explicit click; nothing fetches on
a timer. A local branch whose upstream disappeared is marked **upstream gone** until it is pushed
again; Pull stays disabled for it.
**Pull** fetches the branch upstream, classifies the result and only
fast-forwards; a diverged branch stops with the ahead/behind counts and a terminal hint. A pre-pull
checkpoint snapshot is taken when the worktree has something to record. **Push** updates the
configured upstream, publishes a new branch with `-u`, and stops on a non-fast-forward rejection.
A local pre-push hook that blocks the push is reported as a hook rejection, not as a
non-fast-forward update. Tachograph never force-pushes and never deletes a remote branch. **Push
all clean** in the Branches
tab previews every worktree, preselects the clean ones and keeps dirty or detached worktrees visible
but blocked. Each branch has its own checkbox and shows whether it will be pushed or published; the
batch pushes the confirmed branches one after another, so a rejected branch does not stop the rest.

**Merge** integrates a source branch into a selectable target in three modes: a squash commit, a
real merge commit with `--no-ff`, or a fast-forward. Squash and merge require a message; a single
source commit supplies an editable squash suggestion. Fast-forward is unavailable when the target
has commits the source does not have. The target must be clean and a checkpoint is recorded first.
The dialog runs in both directions. A worktree row's **from main** targets that worktree, takes the
main branch as the source and preselects the merge commit, which is how a parallel worktree stays
current. The Changes branch bar offers the same action, and both entry points are enabled only
while main has new commits. The main branch is never a cleanup candidate, so the reverse direction
never offers to delete it. After a successful merge or squash the Git drawer shows a **Merge
finished** alert offering to delete the source branch directly. A squash needs an explicit force
choice because its source commits are not ancestors of the target; when the source is checked out
in a linked worktree, the same offer removes that
worktree together with its branch, with a separate force choice for uncommitted files. Remote
branches are never touched. If the removed worktree is the one currently open in Changes, the view
falls back to the project's main worktree instead of keeping the dead path.
A conflict is detected and listed, but Tachograph does not resolve it: **Abort merge** is the only
in-app action, and the terminal finishes or abandons the operation. **Amend** rewrites the current
tip with a new message and the staged files; a published commit requires an explicit opt-in and the
dialog warns that the old hash stays reachable only through the reflog until pruning. The History
detail offers **Rewrite last commit…** when the selected commit is the tip of a checked-out
worktree. An unsigned tip can be re-signed: the dialog preselects signing when a signing key is
configured and passes `-S`, so the rewrite also works when `commit.gpgSign` is false. The rewrite is
refused when the branch moved after the commit was selected. **Combine**
rewrites a contiguous run ending at a checked-out branch tip into one commit with `reset --soft`
plus `commit`; published history requires an explicit opt-in.

Git mutations run in the background through the project operation manager: one operation per
project at a time, while other projects stay usable. The affected project shows a running chip in
the project list, and the Git drawer shows a running banner with the operation kind and elapsed
time. Only that project's mutating Git actions stay disabled until it finishes. Mutation dialogs
close as soon as the backend accepts the operation; completion and failure appear as toasts and in
the operation strip. Fetch may be cancelled while queued or running; pull, push, commit, squash and
abort are not interrupted once started. The snapshot gate keeps the recorder from taking a snapshot
while an operation writes the worktree. Mutating HTTP requests reject a foreign
`Origin`, require a loopback `Host`, and require `Content-Type: application/json` when a body is
present.

```text
POST /api/v1/git/stage              {"path": "...", "files": ["src/a.go"], "all": false}
POST /api/v1/git/unstage            {"path": "...", "files": ["src/a.go"], "all": false}
POST /api/v1/git/revert             {"path": "...", "file": "...", "oldPath": "...", "staged": false}
GET  /api/v1/git/ignore?path=<worktree>&file=<path>
POST /api/v1/git/ignore             {"path": "...", "file": "...", "pattern": "..."}
POST /api/v1/git/commit             {"path": "...", "message": "..."}
GET  /api/v1/git/amend?path=<worktree>
POST /api/v1/git/amend              {"path": "...", "message": "...", "allowPublished": false, "sign": false, "expectedHead": "<hash>"}
POST /api/v1/git/fetch              {"path": "..."}
POST /api/v1/git/pull               {"path": "...", "strategy": "ff-only"}
POST /api/v1/git/push               {"path": "...", "publish": false, "remote": "origin"}
POST /api/v1/git/operations/cancel  {"id": "op_..."}
GET  /api/v1/git/operations/output?id=<operation-id>
GET  /api/v1/git/merge?path=<target>&source=<branch>
POST /api/v1/git/merge              {"path": "<target>", "source": "<branch>", "mode": "squash|merge|ff-only", "message": "...", "allowUnrelated": false}
POST /api/v1/git/merge/abort        {"path": "<target>"}
GET  /api/v1/git/squash?path=<target>&source=<branch>
POST /api/v1/git/squash             {"path": "<target>", "source": "<branch>", "message": "...", "allowUnrelated": false}
POST /api/v1/git/squash/abort       {"path": "<target>"}
GET  /api/v1/git/combine?path=<worktree>&commit=<hash>&commit=<hash>
POST /api/v1/git/combine            {"path": "...", "commits": ["..."], "message": "...", "allowPublished": false}
```

The CLI speaks to the same API and must run inside a managed worktree:

```text
tachograph changes [PATH] [--json]
tachograph stage PATH... [--all]
tachograph unstage PATH... [--all]
tachograph commit -m MESSAGE [--amend [--allow-published] [--sign]] [--json]
tachograph tag NAME [REF] [-m MESSAGE] [--annotated] [--push] [--remote NAME]
tachograph tag push NAME [--remote NAME]
tachograph graph [--limit N] [--json]
tachograph compare BASE [HEAD] [--file PATH] [--mode feature|both] [--json]
tachograph fetch [--json]
tachograph pull [--json]
tachograph push [--set-upstream] [--remote NAME] [--json]
tachograph merge SOURCE -m MESSAGE [--mode squash|merge|ff-only] [--into PATH] [--allow-unrelated]
tachograph squash SOURCE -m MESSAGE [--into PATH] [--allow-unrelated]
tachograph squash SOURCE --preview [--json]
tachograph squash --abort [--into PATH]
tachograph combine HASH... -m MESSAGE [--allow-published] [--json]
```

**Credentials** are delegated to Git: the user's credential helper, SSH agent and SSH configuration
are used unchanged. `GIT_TERMINAL_PROMPT=0` prevents a hidden password prompt from hanging the app.
Every Git command runs with its working directory and `PWD` set to the target worktree, so hooks
see the project directory and `mise x` inside a hook reads that worktree's local mise
configuration.
If authentication needs a terminal, the operation fails with Git's message and a hint to run the
same command in `tachograph shell` or a terminal. HTTPS tokens in remote URLs are redacted before an
operation is stored or shown.

### Recorder core

The history store works without the UI or the watcher:

```bash
tachograph history init /path/to/worktree
tachograph history snapshot /path/to/worktree
tachograph history snapshot /path/to/worktree   # prints "no changes"
```

The first command creates or reuses:

```text
~/.local/share/tachograph/history/thought-keeper-3c0903a6/
├── repo/                                  history repository, shared object store
└── worktrees/thought-keeper-652d21d7/    linked-worktree placeholder
    └── core.worktree = /home/seba/Code/.../thought-keeper
```

`repo/` is the history repository itself (its main worktree is empty; it only carries `.git` and the
shared object store). `worktrees/<name>/` are linked worktrees of that repository, one per real
project worktree; each contains only a `.git` file and points its `core.worktree` at the real
directory. The real project worktree is never duplicated.

Names are `<slug>-<8 hex>`: the slug comes from the project name or the worktree directory, the hash
is the first eight hex characters of SHA-1 over the absolute Git common dir or worktree path. The hash
is the stable identity; the slug is there to keep the paths readable.

Each worktree gets its own branch (`wt/<worktree-dir>`) and index. A snapshot is a commit in that
branch with the message `snap: <RFC3339> [<branch>@<head>]`; the initial commit is
`base: history initialized`. The hidden initialization baseline lives in
`refs/tachograph/init/<worktree-dir>`; compaction keeps the prefix up to the baseline in place and
never folds it into an `archive:` root, so the visible snapshots always stay distinguishable from the
source copy. The project's own branches, index and reflog stay untouched. Use `history.root` in the
config or `--data-dir DIR` to keep the history somewhere else.

### Icons

The app icon is the studio pictogram on its quartic-squircle tile (`x⁴ + y⁴ = r⁴`), generated from
`web/icons/pictogram.svg` (a copy of `studio-page/design/pictograms/tachograph.svg`) by
`web/scripts/render-icons.mjs`:

```bash
task icons          # regenerate the desktop app icon and the tray state icons
task generate:icons # derive build/windows/icon.ico and build/darwin/icons.icns for packaging
```

The studio pictogram in the Codebook keeps its own squircle tile for the card; the app/tray renderer
derives the Wails app icon and the tray state badges from the same artwork. On Linux, starting the
desktop app writes the matching XDG `.desktop` entry and a 512 px hicolor icon under
`~/.local/share/{applications,icons}` so the app appears with its icon in the Dash and dock.

The tray icon carries the aggregate recorder state as a colored badge: gray for **idle** (nothing
is live or recording is paused), blue for **polling**, and green for **watching** (watchexec is
live). Watching wins over polling when worktrees are in both states. When a Tachograph update is
available, the tray shows an orange update badge and an **Update available** menu item until it is
installed.

---

## Configuration

The config lives at `~/.config/tachograph/config.yaml` and is created on first run. See
[`config.example.yaml`](config.example.yaml).

```yaml
server:
  port: 9211
ui:
  open: true
  activeOnly: false
autostart: false
checkForUpdates: true
watcher:
  engine: auto
  debounceMs: 1500
  pollIntervalMs: 10000
  pollIntervalMaxMs: 120000
  hibernateAfterMs: 300000
  workers: 4
  ignore: [.git, node_modules, dist, build, .cache]
history:
  root: ''            # default: $XDG_DATA_HOME/tachograph/history
  compaction:
    enabled: true
    interval: 1h
    autoGc: true
    keepMinimum: 50
    keepAllFor: 24h
    hourlyFor: 168h
    dailyFor: 720h
    maxAge: 2160h
    archive: true
git:
  pull: ff-only
  merge: squash
  fetchPrune: true
  allowUnrelatedHistories: false
  graphLimit: 200
  timeout: 2m
  outputLimit: 262144          # full output for the details dialog
  outputPreviewLimit: 16384    # preview embedded in the status stream
worktrees:
  patterns:
    - ~/worktrees/*
  on_create:
    - copy:
        path: .env
        optional: true
    - copy:
        path: .env.local
        optional: true
    - copy:
        path: .env.*.local
        optional: true
roots:
  - /home/seba/Code
```

---

## How it works

- A **root** is a directory that Tachograph scans for repositories and worktrees.
- A **project** is a Git repository with one or more worktrees.
- Each **worktree** gets a recorder; changes become snapshot commits in a separate Git-backed history
  store. `watchexec` is the primary trigger, polling the fallback.
- The history store is one repository per project, with one linked-worktree placeholder and one
  branch per project worktree. The project's own branches, index and reflog stay untouched.
- A new **worktree** can run lifecycle actions: copy local files such as `.env` or `.env.local` from
  the main worktree and run a local setup command before the first snapshot.
- The UI shows the timeline per worktree, filters it by file, shows a read-only snapshot diff and
  reverts a snapshot or range into the worktree.

The product plan lives at [`docs/plans/tachograph.md`](docs/plans/tachograph.md).

---

## Documentation

Detailed documentation lives in [`docs/README.md`](docs/README.md). Start there for the document map
and reading paths.

- [Architecture](docs/architecture.md): process model, discovery, Wails status events, the control API,
  the embedded frontend, persistence and concurrency.
- [Recording and history](docs/recording.md): snapshot contents, the history store layout,
  initialization, the trigger pipeline, timeline, revert, labels and retention.
- [Git integration](docs/git-integration.md): the exact Git CLI invocations for both repositories,
  ref and path validation, diff rendering, locking, credentials and safety rules.

---

## Not implemented yet (0.x)

- Onboarding / first-run guidance
- SQLite metadata (state is re-scanned on startup)
- `post-checkout` notification and manual `worktree setup` command
- Native installers (deb, rpm, MSI, pkg)
- Optional, explicit remote backup (sync and telemetry are non-goals)

---

## Stack

- Go (CGO-free), `github.com/gogpu/systray`
- Svelte 5 + Vite, embedded into the binary
- `git` CLI for repository operations
- `watchexec` as the primary trigger, polling as fallback
- SQLite for metadata (deferred)

---

## License

Tachograph is licensed under the [Mozilla Public License 2.0](LICENSE) (MPL-2.0).

Release notes and binaries are published on the
[GitHub releases](https://github.com/TheFranconianCoder/tachograph/releases) page.
