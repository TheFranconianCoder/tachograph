# Portier integration (optional)

Tachograph runs as before without Portier. The integration is an opt-in
choice: Portier owns a stable origin, starts `tachograph app` on demand and
proxies it over a Unix socket. The tray, autostart and normal loopback service
are unchanged for standalone use.

## Requirements

- The `portier` CLI on `PATH`.
- The installed Tachograph binary, not a `go run` temporary build.

`tachograph install` fails with a clear message when Portier is missing. It does
not install Portier.

## Commands

```bash
tachograph install      # register this installation with Portier
tachograph uninstall    # remove the registration; history and config stay
tachograph restart      # restart the Portier-managed instance
tachograph status       # status through the registered origin
tachograph open         # open the registered origin (or the standalone URL)
```

Flags:

```text
--name NAME        portier registration name (default: tachograph)
--config PATH      config file
--mode lazy|eager  start behavior (default: eager)
--mise             run through `mise exec`
--mise-tool NAME   mise executable name (default: --name)
--mise-dir DIR     mise config directory (optional)
--mise-bin PATH    mise binary (optional)
--no-open          do not open the URL after registration
```

The default is `eager`: Tachograph records worktree history in the background,
so it should run from login rather than only while a window is open. Use
`--mode lazy` when it should start on the first request and stop when idle.

## Identity

Portier registers an app by its **name**, not by its binary path. The name is
independent of the mise tool name:

```text
tachograph install --name tachograph --mise --mise-tool tacho
```

After a successful registration, `tachograph install` writes `portier.json` next
to `config.yaml`:

```json
{
  "name": "tachograph",
  "origin": "127.0.0.231:41001",
  "registered_at": "2026-12-13T…"
}
```

`status`, `open`, `restart` and `uninstall` read this pointer. If it is missing,
they use the standalone URL / the name `tachograph`; `--name` overrides it.

## What Portier starts

In Portier mode Tachograph listens on a Unix socket instead of the loopback TCP
port:

```text
tachograph app --config <config> --socket /run/user/…/tachograph.sock
```

There is no tray and no browser opening in this mode. Portier holds the public
origin, proxies HTTP and keeps the origin stable across restarts. Tachograph
holds an exclusive lock next to the socket and refuses to start when a live
listener already answers there, so a stale Portier supervisor or a manual
start cannot silently take over the path.

**The app does not listen on `127.0.0.1:9211` in Portier mode.** That URL and
any PWA installed from it are a different origin and will not reach the managed
instance. Open the origin Portier reports (`tachograph install` prints it,
`tachograph status` writes it to stderr, `tachograph open` opens it) and install
the PWA from that origin. The app's own
login entry is removed in socket mode; Portier is the only login instance.
Disabling autostart from the UI is refused while Portier manages the app.

The API exposes `POST /api/v1/quit` for a graceful shutdown. Portier uses the
lightweight `/api/v1/health` for readiness and leaves `/api/v1/status` to the
UI and CLI.

## Keeping the backend active

The SPA keeps one `GET /api/v1/events` SSE connection open for the whole
session. Portier counts that live request as activity, so a `lazy` Tachograph is
not idle-stopped under an open window. Closing the PWA ends the stream; after
`idle_timeout` Portier stops the app. With the default `eager` mode this matters
less; the app is meant to stay up.

## Troubleshooting

`tachograph install` waits for the app to become ready through Portier. When it
does not, the command prints the origin and the error, and it still writes
`portier.json`: Portier keeps the registration, so the origin stays valid.

- Open the printed origin. A failed app shows the real error. `portier status
  tachograph` and `portier logs tachograph` have the same detail.
- If the daemon was rebuilt but not restarted, its readiness probe can be
  stale. `portier doctor` reports a binary that is newer than the running
  daemon; run `portier restart`, then `tachograph install` again.
- `tachograph install` upgrades the manifest in place, so re-running it also
  moves the readiness path from an older registration to `/api/v1/health`.
- Portier is ready only when the app answers that health path with a loopback
  `Host`. A `403` in `portier status` means the running daemon predates that
  behavior; restart it.

## Updates and restarts

- `eager` (default): after `mise upgrade` or a new binary, run
  `tachograph restart`.
- `lazy`: closing the PWA and waiting for the idle stop is enough; the next open
  starts the new version.
- The origin is preserved across re-registration, so the installed PWA keeps
  working.
- `tachograph install` is idempotent; re-running it updates the registration and
  preserves the origin.

## Uninstall

`tachograph uninstall` removes the Portier registration and the local
`portier.json` pointer. It does not delete the config, the history store or the
installed PWA. Remove the PWA from the browser separately.

## Standalone mode

`tachograph` without arguments still starts the TCP service on
`127.0.0.1:9211`, opens the UI and shows the tray. That standalone PWA is a
different origin from the Portier-managed one. `tachograph install` refuses
while such a standalone instance is running, because Portier would start a
second process on the same history store.
