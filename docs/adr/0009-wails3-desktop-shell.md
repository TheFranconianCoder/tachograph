# ADR 0009: Wails3 desktop shell

- Status: Accepted
- Date: 2026-12-27

## Context

Tachograph originally ran as a tray-resident Go server that served an embedded Svelte PWA on
loopback and streamed status over SSE. That required a browser/PWA installation, a loopback HTTP
server for every UI interaction, and platform-specific PWA/window-control handling. Steward already
uses the studio Wails3 fork with the lazy purego backend as its desktop shell.

Keeping the recorder, tray and Wails window in a single process coupled the window lifetime to the
tray supervisor: closing the window hid it instead of freeing its webview, and a native quit or
terminal interrupt could not reliably stop the Wails event loop.

## Decision

- Tachograph 2.0 is a Wails3 desktop application split into two processes, modeled on Steward. The
  tray supervisor owns the recorder, the loopback control API, the tray icon (`gogpu/systray`) and
  the autostart lifecycle. The Wails GUI is a supervised child process launched on demand with
  `--gui`.
- Closing the GUI window ends the GUI child process while recording and the tray continue. Opening
  Tachograph or clicking the tray launches a fresh GUI child process with a new webview and clean
  frontend state.
- The GUI child's Wails-bound `WailsService.Invoke` sends newline-delimited JSON API requests to the
  supervisor over stdout and receives correlated responses, commands and status snapshots over
  stdin. The supervisor executes the existing validated API handler in-process and writes the
  response; it never asks the GUI child to call the loopback HTTP listener. Status snapshots are
  re-emitted as the `tachograph:status` Wails event. No browser, PWA manifest, static web server or
  SSE stream is involved.
- The tray supervisor handles `SIGINT`/`SIGTERM` and tray Quit by stopping the GUI child, removing
  the tray, cancelling background loops and shutting down the control server. On Linux an
  interactive terminal launch detaches the supervisor into its own session and logs to
  `$XDG_STATE_HOME/tachograph/tachograph.log` unless `--foreground` is passed. A per-user IPC socket
  lets a later launch ask the running tray to open or focus the GUI.
- The existing validated application handlers remain the single internal surface behind the stdio
  Wails bridge and the loopback-only headless/CLI control API.
- `task dev` / `wails3 dev` is the development exception, matching Steward's direct `--gui` entry
  point: the Wails GUI runs as the primary process with an in-process backend on port `19211`, no
  tray, IPC socket or separate GUI child, and waits for `FRONTEND_DEVSERVER_URL` before creating
  the Wails app. Production keeps the tray supervisor and stdio GUI child split.
- Builds pin the studio Wails fork (`github.com/TheFranconianCoder/wails/v3` commit
  `1e9bfdd24e86`) through a `go.mod` replace with `production,purego,nofakecgo` tags and
  Wails-generated TypeScript bindings in `web/bindings`.
- Release packaging follows Steward: raw Linux binaries in `bin/`, a Windows executable with
  embedded icon and manifest, and a universal `Tachograph.app` zip; `task release:checksums`
  writes `bin/SHA256SUMS`.
- Self-update follows Steward: the tray supervisor runs the six-hour GitHub release check and
  caches state, while the GUI child initializes the native Wails updater with the GitHub Releases
  provider and handles install locally. `updater.HandleHelperMode()` runs before startup, a
  successful install hands off through `updater-restarting` and the reopen marker so the relaunched
  tray opens a fresh GUI, and the tray closes IPC before the helper swaps the binary or app bundle.

## Consequences

- Users launch a native desktop window and tray; no browser or installed PWA is involved.
- Closing the window still leaves recording running in the tray; reopening it starts a fresh UI
  process instead of reusing hidden state.
- Tray Quit and Ctrl-C stop the whole application cleanly.
- Frontend type checks cover the generated Wails client and Svelte components.
- The GUI child reaches the tray supervisor only over its stdio pipes, while CLI client commands
  continue to use the loopback control API directly.
- PWA-only launcher, Portier and browser multi-window code are removed.
