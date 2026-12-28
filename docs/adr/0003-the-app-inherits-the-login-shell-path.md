# 0003 — The app inherits the login shell's PATH

**Status:** accepted

**Date:** 2026-11-29

## Context

Tachograph is usually started from a desktop launcher or from the autostart entry, not from a
terminal. That process inherits the session's `PATH`, which in practice does **not** contain the
entries the user's shell adds at login: mise shims (`~/.local/share/mise/shims`), `~/.local/bin`,
language toolchains.

The app itself survives that, because `git` is a system binary. The failure appears one level down,
where a child process resolves another tool by name:

```text
git commit → .git/hooks/pre-commit → lefthook → task format:go → go / pnpm
```

Every one of those resolves through `PATH`. Started from the launcher, the commit fails with
`sh: 1: task: not found` even though the identical command works in a terminal. The same applies to
the optional tools the app resolves at startup (`watchexec`, `delta`, `difftastic`).

A wrapper around the hook commands or a hardcoded shims directory would fix this one case and drift
from the environment the user actually has.

## Decision

- At `app.New`, **before** any tool is resolved, the app asks the user's login shell for its
  environment: `$SHELL -ilc env`, bounded by a 4 s timeout.
- The **last** `PATH=` line of that output wins. `env` prints the environment as a plain list in
  bash, zsh and fish alike, and taking the last line ignores banners, prompt noise and an earlier
  PATH printed before the rc files ran.
- The value replaces the process `PATH` (`os.Setenv`) when it differs. Every child - Git and its
  hooks, `watchexec`, diff tools, lifecycle shell steps, the browser opener - then sees the same
  environment a terminal would have. The lookup runs once, not per command.
- The hook configuration is **unchanged**: hooks keep calling `task`.
- `TACHOGRAPH_SHELL_ENV=0` (also `false`, `no`, `off`) disables the lookup. Windows is skipped, as
  it has no login shell.
- When the shell fails, times out or prints no usable PATH, the inherited `PATH` stays and the app
  starts normally. The replacement is logged once (`PATH adopted from the login shell`).

## Consequences

- A commit or push from the app runs the same hooks as one from a terminal, with the same tools.
  This is what makes `task check` in the pre-push hook usable from the UI at all.
- The user's rc files execute once per app start, as they would for a terminal. That is their own
  code, but it means startup can inherit a slow or broken rc; the timeout and the opt-out bound that.
- The PATH is process-wide for the lifetime of the app. A tool installed later in the session needs
  an app restart, exactly like a shell started before the install.
- A wrong PATH in the user's shell is faithfully adopted; the app does not second-guess it.
- This is convenience, not a security boundary: the app still runs with the user's privileges, and
  the hooks it triggers are the repository's own.
