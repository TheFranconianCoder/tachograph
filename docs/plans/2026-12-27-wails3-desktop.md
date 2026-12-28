# Wails3 Desktop Conversion (2.0.0)

## Goal

Replace Tachograph's embedded PWA and browser/SSE transport with a native Wails3 desktop app modeled on Steward. Keep the recorder, history store, Git workflow and CLI behavior intact while removing PWA-only surfaces.

## Decisions

- Wails3 (studio fork `github.com/TheFranconianCoder/wails/v3`, `production,purego,nofakecgo`) owns the desktop window and event channel. The tray supervisor uses `gogpu/systray` and supervises the Wails GUI as a separate child process, matching Steward.
- The GUI child is launched on demand with `--gui` and exits when its window closes; the tray supervisor keeps the recorder, loopback control API and tray alive, and reopening starts a fresh GUI process.
- The frontend talks to the core through a Wails-bound service (`Invoke` JSON bridge over the existing validated request surface) and receives status updates through a Wails event (`tachograph:status`). The GUI child's service exchanges newline-delimited JSON requests and responses with the supervisor over stdin/stdout; no GUI traffic uses HTTP. The supervisor writes coalesced status frames and focus commands to the child's stdin.
- The loopback API remains for headless/CLI control commands; no static web UI or PWA assets are served. Tray Quit and terminal signals stop the GUI child and shut the supervisor down cleanly. The tray detaches from interactive terminals like Steward (with `--foreground` for debugging), hosts a per-user IPC socket for later open/focus requests, and the GUI shows a loading state until its first status response.
- Portier and PWA-specific smart-open/window-control code are removed. Native desktop/packaging replaces them.
- Version is prepared as 2.0.0 in package metadata and docs.

## Steps

- [x] Add Wails3 dependency/build metadata (go.mod, build config, icons, Taskfile, frontend runtime dependency).
- [x] Embed only built frontend assets; remove PWA manifest/index links and static HTTP handler.
- [x] Add Wails-bound service and status event hook; keep existing app/CLI endpoints working headlessly.
- [x] Split the desktop runner into a tray supervisor process and a supervised Wails GUI child process with clean shutdown on tray Quit and terminal signals.
- [x] Switch frontend API helpers to Wails bindings and App status stream to Wails events; remove SSE/single-window/PWA window-controls code. Use Wails window controls in AppLayout.
- [x] Rewire CLI app startup to launch the tray supervisor with a GUI child; keep headless escape hatch.
- [x] Update docs/README/ADR/plans and version metadata for 2.0.0.
- [x] Run `task check`, build desktop binary, verify release/package tasks where possible.

## Acceptance

- `tachograph` launches a frameless Wails window from the tray supervisor; closing the window ends the GUI child while recording continues, and tray open starts a fresh window.
- `tachograph` can be stopped via tray Quit and terminal Ctrl-C without a hard kill.
- No `/api/v1/events` SSE or PWA manifest/service-worker/browser launch remains.
- All frontend Git, timeline, recorder and settings actions work through Wails bindings; status updates arrive as Wails events.
- `tachograph --headless` / CLI control commands keep working against the loopback control API.
- `task check` passes and `task build` produces a Wails-tagged binary.
- The GUI child exchanges API requests, responses, focus commands and status frames with the tray supervisor exclusively over stdio.
