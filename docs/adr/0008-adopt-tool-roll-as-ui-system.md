# ADR 0008: Adopt Tool Roll as the UI design system

## Status

Accepted (2026-12-26)

## Context

Tachograph's PWA carried its own copy of the warm-paper/graphite palette, shared element styles
and UI primitives described as the Thought Keeper design system. The other studio applications
share the same visual language through Tool Roll, a Svelte 5 component library with exported
tokens, theme helpers and controls. Keeping a private copy in `web/src/app.css` meant duplicated
visual rules and made Tool Roll improvements unavailable to Tachograph.

## Rules & Solutions

- **Tool Roll is the source of truth.** `web/package.json` depends on the pinned Tool Roll
  release (`github:TheFranconianCoder/tool-roll#v0.4.0`), `web/src/main.ts` imports
  `tool-roll/style.css`, and components consume `--tr-*` tokens. Tachograph must not declare its
  own colour palette, radius scale or font family definitions.
- **Fonts come from Tool Roll's stack.** Tool Roll's stylesheet loads self-hosted Inter Variable
  and Fira Code (latin 400/600) through its bundled `@fontsource` dependencies; Tachograph has no
  direct font dependencies or font imports. The old JetBrains Mono font is removed, and the OFL
  license files remain available under `web/public/fonts/`.
- **Use the library components.** Dialogs use `Dialog`, confirmations use `ConfirmDialog`, inputs
  use `Input`/`SearchInput`/`Textarea`, buttons use `Button`/`IconButton`, status uses
  `Badge`/`Chip`/`Lamp`, and cards/content use `Card`/`PageHeader`/`Stat`/`KeyValueList`/`Alert`.
- **AppLayout is the application shell.** `web/src/App.svelte` renders Tool Roll `AppLayout`
  (topbar brand, built-in Settings/Theme actions, connection chip in the profile slot, framed main
  scroll surface, scroll-to-top FAB). Tachograph has no sidebar navigation, so AppLayout runs in its
  no-sidebar mode and moves the brand into the topbar. The custom shell/topbar/footer markup and
  custom window-controls-overlay CSS are removed; AppLayout owns window chrome, scrolling, theme
  cycling and the scroll-to-top button. Settings opens a Tool Roll `Dialog` for the theme selector
  and runtime summary.
- **App-specific composites stay local.** `web/src/components/ui/` keeps only thin adapters for
  Tachograph's historical icon names, tooltip action layer, path highlighting/filtering and
  sync/dirty indicators. These adapters delegate to Tool Roll tokens/components rather than
  reimplementing a second design system.
- **Domain surfaces keep their layout.** Complex Git views (timeline, commit graph, diff panes,
  branch comparison and partial staging) keep their URL state, keyboard shortcuts and layout
  classes but use Tool Roll controls and tokens. Read-only diff, patch and output regions opt into
  selection with `.tr-selectable`.
- **Consequences:** visual changes that belong to the shared studio language are made in Tool Roll
  and released there; Tachograph updates its pinned Tool Roll release tag. A Tool Roll change is
  not duplicated locally, and the web type check covers component prop usage.
