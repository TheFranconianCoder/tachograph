# 0004 — Tests ignore the developer's Git configuration

**Status:** accepted

**Date:** 2026-11-29

## Context

The pre-push hook runs `task check`, which runs `task test:go` (`go test` with the Wails tags). Several tests build Git
repositories in temporary directories and create commits, branches and tags. Their helpers started
`git` with the inherited environment, only adding `LC_ALL=C` and `GIT_TERMINAL_PROMPT=0`.

One fixture in `internal/gitflow` creates a tag with a plain `git tag v0.1.0`. On a machine where
the global configuration sets `tag.gpgSign=true`, Git turns that into a signed annotated tag and
opens `TAG_EDITMSG` in `$GIT_EDITOR`. Started from a Git hook there is no usable terminal, so the
editor stops (SIGTTIN) and everything above it waits: the test binary, `go test`, `task`, `lefthook`
and the push. The push shows no progress because the hook's output is buffered until it exits.

Production code is not affected: `internal/gitflow/tag.go` already passes `--no-sign` for
lightweight tags and `-a -m` for annotated ones.

## Decision

- Tests never see the developer's global or system Git configuration:
  `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1`.
- No Git invocation in a test can wait for a terminal or a human:
  `GIT_TERMINAL_PROMPT=0`, `GIT_ASKPASS=true`, `GIT_EDITOR=true`, `GIT_SEQUENCE_EDITOR=true`,
  `EDITOR=true`, `VISUAL=true`.
- The rules live in one place, `internal/testutil.GitEnv`, and are applied twice:
  - `TestMain` in every package that touches Git (`app`, `diffview`, `discovery`, `gitflow`,
    `history`, `lifecycle`, `recorder`) applies them to the process, so tests that run Git through
    production code are isolated too;
  - every test helper that starts `git` appends them to the child environment, so a test cannot
    accidentally opt back into the developer's configuration.
- Fixtures that create tags pass `--no-sign`, mirroring production.
- `Engine.env` also disables the editor and the merge message: a desktop app has no terminal to
  hand to Git, and an operation that waits for one would block the UI.

## Consequences

- The suite behaves the same on every machine, with or without signing keys, hooks, templates or a
  graphical editor. Reproducing a user's environment is an explicit test, not the default.
- A test that needs the developer's configuration must now opt in explicitly; none does.
- The app still honors the user's signing, hooks and aliases - only the interactive paths are
  closed.
- A hook that blocks for another reason (a slow script, a network wait) still blocks the push;
  visible progress is a separate concern from this isolation.
