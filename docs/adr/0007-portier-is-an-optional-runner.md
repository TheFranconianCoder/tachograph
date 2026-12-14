# 0007 — Portier is an optional runner, not a dependency

Status: accepted

- The normal app is unchanged. Portier is opt-in through
  `tachograph install`; without it Tachograph keeps its loopback service, tray,
  autostart and browser opening exactly as before.
- `tachograph install` registers by **name**, stores the pointer in
  `portier.json` next to `config.yaml`, and never treats the binary path as the
  identity. `uninstall` removes only the registration; history and config stay.
- Portier mode starts `tachograph app --config … --socket …`. Socket mode is
  headless and never opens a browser. It also removes Tachograph's own login
  entry, because Portier must be the only login instance.
- `POST /api/v1/quit` gives Portier a graceful stop; `/api/v1/status` reports
  `lifecycle`.
- A mise installation uses the mise runner (`--mise --mise-tool`); Portier
  resolves the version at each start and never stores the version path. Portier
  itself is installed from a concrete binary path.
- The SPA keeps one `/api/v1/events` SSE stream open. Portier counts it as
  activity, so a lazy app is not idle-stopped under an open window.
- Consequences: Portier remains a separate supervisor and proxy; Tachograph does
  not grow a package manager, an autostart implementation or a PWA launcher.
  The default Portier mode is `eager`, because the recorder is meant to run in
  the background.
