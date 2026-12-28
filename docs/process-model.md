# Process Model and Communication

Tachograph separates desktop lifecycle from the window/webview process in production. Development uses a
single Wails process so it matches Steward's `task dev` path. This document is the reference for which
process owns which state and how the pieces communicate.

## Process roles

| Role | Entry point | Owns | Does not own |
| --- | --- | --- | --- |
| Tray supervisor | `tachograph` / `tachograph app` (detached on Linux terminals unless `--foreground`) | Config, history store, recorder supervisor, Git engine and operations, watcher, loopback control API, update check loop/state, tray icon/menu, IPC endpoint, autostart/desktop entry, GUI child lifetime | Wails window or webview, native updater download/swap |
| Wails GUI child | `tachograph --gui` launched with `TACHOGRAPH_TRAY=1` | Wails window, embedded/Vite frontend, generated `WailsService` binding, status event delivery, native Wails updater instance | Recorder, history, Git execution, filesystem state beyond rendering |
| Headless / socket service | `tachograph --headless` or `tachograph --socket <path>` | The same `App` service and background loops, exposed on loopback HTTP or a Unix socket | Tray, IPC endpoint, GUI child |
| CLI client | `tachograph status`, `open`, `apply`, Git subcommands, etc. | Command validation and output | Service state; it calls the running service over loopback HTTP |
| Standalone development GUI | `tachograph --gui --port 19211` with `TACHOGRAPH_TRAY` unset, used by `task dev` | Wails window and an **in-process** `App` backend (recorder, history, loops, loopback API on port 19211) | Tray, IPC endpoint, desktop entry, autostart, GUI child, login-shell PATH rewrite |

Production desktop launches always split into the tray supervisor and one supervised GUI child. `task dev`
is the deliberate single-process exception, matching Steward's direct `--gui` development path. There is no
`--no-tray` supervisor mode.

## Production: tray supervisor and GUI child

```text
tachograph app (tray supervisor)                         tachograph --gui (Wails child)
┌──────────────────────────────────────────┐             ┌────────────────────────────────────┐
│ App: recorder / history / Git / watcher  │             │ Wails window + embedded/Vite UI    │
│ loopback HTTP API (127.0.0.1:9211)       │             │ generated WailsService binding      │
│ tray icon/menu, IPC socket               │             │ frontend apiCall / status event     │
│ GUIProcess                               │             │ guiClient (stdout RPC, stdin reader)│
└──────────────────────────────────────────┘             └────────────────────────────────────┘
        │ stdin: JSON status / focus / RPC responses ────────────────▶ │
        │ ◀──────────── stdout: JSON API requests ───────────────────── │
        │ stderr: inherited child logs                                  │
        │                                                               │
        └── loopback HTTP API is for headless/CLI clients only ─────────┘
            (the GUI child never calls it)
```

### Stdio protocol

The supervisor and GUI child exchange newline-delimited JSON frames. One frame is one line; the buffer
limit is 64 MiB (`desktop.MaxMessageSize`).

| Direction | Frame | Fields |
| --- | --- | --- |
| Child stdout → supervisor stdin-reader | API request | `type: "request"`, `id`, `method`, `path`, `body` |
| Child stdout → supervisor stdin-reader | GUI event | `event: "updates"`, `"updater-restarting"`, or `"updater-restart-failed"` (optional `count`) |
| Supervisor → child stdin | API response | `type: "response"`, `id`, `ok`, `body` or `error` |
| Supervisor → child stdin | Status snapshot | `type: "status"`, `status` (complete `Status` document) |
| Supervisor → child stdin | Focus window | `type: "focus"` |

- Request IDs are monotonic per GUI client. The child keeps a pending map and resolves concurrent calls by
  ID; requests time out after five minutes. Pending calls fail when the child's stdin closes.
- The child writes API requests to stdout through `guiClient.call`. The supervisor's `GUIProcess`
  (`internal/desktop/process.go`) reads stdout and runs each request through `localService.Invoke`, which
  enters the same validated in-process API handler (`WailsService.invokeLocal`). It does not make a loopback
  HTTP request. Responses are written back to the child's stdin.
- The child's `handleGUICommands` reads stdin, resolves RPC responses, emits status snapshots as the Wails
  event `tachograph:status`, and handles `focus` by showing, unminimising, and focusing the window. A status
  received before `ApplicationStarted` is buffered and emitted when Wails starts.
- The frontend calls the generated `WailsService.Invoke` binding. It never opens a socket to the supervisor.
  The frontend subscribes to `tachograph:status` through Wails events.
- The supervisor coalesces status changes in `notifyStatus` for 120 ms before writing one complete status
  frame. Every frame replaces the frontend state; there are no incremental status patches.
- Non-JSON lines on the child's stdout are logged by the supervisor as `GUI: ...`; the child's stderr is
  inherited for normal logs and panics. There is no HTTP connection, SSE stream, or shared memory segment
  between the two processes.
- If the supervisor disappears, the child's stdin reaches EOF and the child quits instead of remaining as an
  orphan.
- On self-update the GUI handles `POST /api/v1/update/install` locally, writes the reopen marker, emits
  `updater-restarting`, and hands off to Wails' helper. The supervisor closes the IPC endpoint and shuts down
  once the GUI child exits; the relaunched tray consumes `reopen-gui-after-update` and opens a fresh GUI.
  `updater-restart-failed` makes the supervisor reopen the IPC endpoint.

### Other channels

| Channel | Endpoints | Purpose |
| --- | --- | --- |
| Loopback HTTP API | `127.0.0.1:<server.port>` (default `9211`) | Headless mode and CLI clients (`status`, `open`, `apply`, Git commands). Guarded by loopback `Host`, same-origin `Origin`, and JSON body checks. Not used by the desktop GUI. |
| Per-user IPC endpoint | Unix socket (`$XDG_RUNTIME_DIR/tachograph.sock` with fallback) or Windows named pipe | Single-instance wake-up only: a later launch sends `open`; the tray supervisor calls `GUIProcess.Open()` to focus or launch the GUI. |
| Wails binding | Child process internal | Frontend `apiCall` → `WailsService.Invoke` → stdio request. |
| Wails event | Child process internal | `tachograph:status` status snapshots to the frontend. |

The loopback API remains the same handler surface as the stdio bridge. It is the client boundary for CLI
and headless operation. HTTP is never a GUI transport: whenever a tray supervisor exists, all GUI backend
communication runs over stdio only; the GUI child has no HTTP client for it.

### Lifecycle

1. A normal `tachograph` launch checks the per-user IPC endpoint. If a tray is already running it asks that
   tray to open/focus the GUI and exits. Otherwise, on Linux from an interactive terminal it detaches into a
   new session and logs to `$XDG_STATE_HOME/tachograph/tachograph.log` unless `--foreground` is passed.
2. `RunTray` writes the desktop entry, listens on the IPC endpoint, creates the `App`, starts the control
   server and background loops, creates the tray icon/menu, then opens the GUI when `ui.open` is enabled and
   `--no-open` is not set.
3. `GUIProcess.Open()` either sends `{"type":"focus"}` to the running child or launches a new
   `tachograph --gui` child with `TACHOGRAPH_TRAY=1`. `TACHOGRAPH_TRAY` is what selects the stdio child
   path; the environment variable is not used by the standalone development path.
4. Closing the Wails window exits only the GUI child. The supervisor keeps recording, the tray stays, and a
   later tray click, macOS reopen, or IPC request starts a fresh child with a clean webview.
5. `SIGINT`/`SIGTERM` and tray Quit run the single shutdown path: request quit, cancel background contexts,
   close IPC, kill the GUI child, remove the tray, stop the service, and close the loopback listener.

## Development: single Wails process

```text
wails3 dev (task dev)
├── blocking build: wails3 task build:dev
├── background:     wails3 task common:dev:frontend  (Vite)
└── primary:        ./bin/tachograph --gui --port 19211
                         └── RunStandaloneGUI
                              ├── wait for FRONTEND_DEVSERVER_URL
                              ├── App backend in-process (loopback API on 19211)
                              └── Wails window + local WailsService (in-process handler)
```

- `build/config.yml` uses the argv form (`command: [wails3, task, common:dev:frontend]`) for the frontend
  background step. This prevents the Wails watcher from adding its own TCP readiness gate. The primary
  GUI starts immediately and waits for `FRONTEND_DEVSERVER_URL` itself with an HTTP probe (up to 60 s).
- `main.go` sends `--gui` to `RunGUIProcess` only when `TACHOGRAPH_TRAY=1`. Without that environment
  variable, `runStandaloneGUI` loads the config/port and calls `RunStandaloneGUI`.
- `RunStandaloneGUI` starts `App.New` with `Dev: true` and `SkipShellEnv: true`, starts the app loops and
  loopback listener on port `19211` for optional CLI access, then creates the Wails app with
  `NewWailsService(instance)` (the local in-process handler). Because there is no tray process in this
  mode, there is no stdio bridge either; no HTTP is involved in GUI calls in either mode. Status updates go
  directly from the app's status sink to the Wails `tachograph:status` event, buffered until
  `ApplicationStarted`.
- `Dev: true` skips autostart writes; the standalone path does not call `EnsureDesktopEntry`, `ipc.Listen`,
  or `RunTray`. `SkipShellEnv` avoids running `$SHELL -ilc env` while developing; the terminal invocation
  already has the right PATH.
- Closing the window ends the standalone `App` and the dev process. Go source changes trigger a Wails dev
  rebuild and restart of the primary process. Vite HMR serves the frontend via `FRONTEND_DEVSERVER_URL`.
- The embedded production build keeps `wails3 dev` out of the release path: `task build` embeds the built
  frontend and `tachograph`/`tachograph app` always use the tray-supervisor desktop lifecycle.

## Mode selection

| Invocation | Selection |
| --- | --- |
| `tachograph` or `tachograph app` | Tray supervisor (`RunTray`) after IPC wake-up, detach check, and `App` start |
| `tachograph --headless` / `--socket` | `App.Run` control service, no tray or GUI |
| `tachograph --gui` with `TACHOGRAPH_TRAY=1` | Supervised Wails child over stdio |
| `tachograph --gui` without `TACHOGRAPH_TRAY=1` | Standalone development GUI with in-process `App` |
| `tachograph status/open/apply/...` | CLI client over loopback HTTP |

## Code map

| Concern | Files |
| --- | --- |
| Entry and mode selection | `cmd/tachograph/main.go`, `cmd/tachograph/commands.go` |
| Update checks and self-update | `internal/updater/`, `internal/app/updater.go`, `internal/app/gui.go`, `internal/app/desktop.go` |
| Tray supervisor and lifecycle | `internal/app/desktop.go`, `internal/app/app.go` |
| GUI child and stdio client | `internal/app/gui.go` |
| Local and stdio `WailsService` | `internal/app/wails_service.go` |
| Child process and wire protocol | `internal/desktop/process.go`, `internal/desktop/protocol.go` |
| IPC endpoint | `internal/ipc/` |
| Frontend binding and status | `web/src/lib/api.ts`, `web/src/App.svelte`, `web/src/lib/focusTrap.ts` |
| Dev config | `build/config.yml`, `Taskfile.yml` |
