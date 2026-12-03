# Falcon: "do I already have this?" in a new extension panel

**Merged:** 2026-12-03 · `feat/falcon-improvements` into `main-sugoi-ahegao` · 4 commits

## What changed

- The Edge extension has a search panel in the page: paste or type a release-style name and
  it shows the scenes in the library it might be, as cards, with a match row (studio,
  performer, date, resolution) saying what agrees with what was typed.
- The popup is gone. A launcher sits bottom right; the toolbar icon turns Falcon on and off
  for the tab, and the panel's settings hold the Stash URL, API key and "start right away".
- A tuning and test bench tab: sliders for the ranking's weights, and saved and generated
  cases showing how each ranks.
- A torrent already on the Pi is reported as **Already on the Pi** and not added again.
- Toasts stack above the panel. An added or already-there toast opens that torrent on
  `/falcon`, which highlights it and scrolls to it. A planned copy shows on the toast, with
  **change** beside it.
- A purple **DEV** badge on the toolbar icon when the extension points anywhere but
  production.

## How it works

- Search: `POST /falcon/api/match`. `internal/falcon/match/` reads the input and ranks;
  `internal/manager/falcon_match.go` reads Stash's library on each search;
  `internal/falcon/match_handler.go` and `match_cases.go` serve it, the tuning and the bench.
- Already there: Add looks the infohash up in qBittorrent first (`onPi` in
  `internal/falcon/service.go`).
- Extension: `panel.js` puts `panel.html` in an iframe in a shadow root; the pages are
  React and shadcn/ui built by Vite into `falcon/extension/dist/`
  ([0013](../decisions/0013-falcon-extension-built-panel-in-iframe.md)).
- Map: [`docs/codebase/07-this-fork.md`](../codebase/07-this-fork.md) (Falcon). API:
  [`falcon/README.md`](../../falcon/README.md).

## Tried and changed

- Result cards: a variant with a highlighted best match, a large first card and dimmed weak
  ones was dropped, with the switch between variants. Cards are one to a row, thumbnail on
  the left, styled after Stash's Scenes page. A performers line was added last (two names,
  the typed ones first, then +N).
- A sister studio's pip is amber, not green: it's related, not the studio typed.
- Toasts: "Slide out" was built beside "Stack on top" with a switch in the dev build;
  Stack on top won and the other was removed. The made-up toast previews stay in the dev
  build's settings.
- The Added toast no longer shows the save path.
- The launcher stays visible and only opens and closes the panel; turning Falcon off is the
  icon's job (and the bar's ×).

## Watch out

- **Edge now loads `falcon/extension/dist/`, not `falcon/extension/`.** Build it
  (`pnpm --dir falcon/extension install && pnpm --dir falcon/extension build`), remove the
  old extension, load `dist/` and enter the Stash URL and API key again.
  Neither `scripts/check` nor `scripts/prod ship` builds or tests it.
- falcon.sqlite gains steps 7 and 8 (`match_tuning`, `match_cases`). They run by themselves
  when Stash starts, without a backup; both only create tables. An older build then
  refuses that falcon.sqlite.
- No Stash schema or fork migration.
- Tuned weights and saved cases belong to one install's falcon.sqlite.
- A search takes about 0.1 s at 4,000 scenes and reads the library each time.

## Follow-ups

- none

## Docs updated

- `docs/codebase/07-this-fork.md`: the library search, already-there, `/falcon?hash=`, the
  extension's build and tests.
- `docs/codebase/11-production-and-dev.md`: `ship` doesn't build the extension.
- `docs/decisions/0013-falcon-extension-built-panel-in-iframe.md`, `docs/decisions/README.md`:
  the new decision.
- `falcon/README.md`: `alreadyThere` and the match routes.
- `falcon/extension/README.md`: building and loading `dist/`, the panel, toasts, tuning.
- `CLAUDE.md`, `.claude/skills/`: none needed; nothing in them became untrue.

## Commits

- feat(falcon): search the library for a release name, and report torrents already on the Pi `c8db328fb`
  > POST /falcon/api/match reads a release-style name by Stash's own studios, performers and
  > dates and ranks the scenes it might be, with tunable weights and a test bench of saved and
  > generated cases (falcon.sqlite steps 7 and 8). Add checks qBittorrent for the infohash
  > first and answers alreadyThere instead of adding or planning again.
  > 
  > Claude-Session: https://claude.ai/code/session_01P6mrRR6qEKHiwRFLJGTecJ
- feat(falcon): extension panel with library search, rebuilt in React and shadcn/ui `81c253654`
  > The popup becomes a panel in the page, an iframe of the extension's own page, so a site
  > can't read results or the API key. It searches the library as you type, shows scenes as
  > cards and has the tuning and test bench on its own tab. Toasts stack above it, link to the
  > torrent and report one already on the Pi. Edge now loads falcon/extension/dist.
  > 
  > Claude-Session: https://claude.ai/code/session_01P6mrRR6qEKHiwRFLJGTecJ
- feat(ui): open /falcon?hash= on that torrent `b5103040c`
  > The extension's toasts link there: the row is highlighted and scrolled to, with one extra
  > poll if the torrent isn't listed yet.
  > 
  > Claude-Session: https://claude.ai/code/session_01P6mrRR6qEKHiwRFLJGTecJ
- docs: Falcon library search, the extension's build, and decision 0013 `461a4136f`
  > Claude-Session: https://claude.ai/code/session_01P6mrRR6qEKHiwRFLJGTecJ

## Footprint

```
69 files changed, 7704 insertions(+), 457 deletions(-)
5.7% docs/
13.0% falcon/extension/src/components/ui/
8.6% falcon/extension/src/components/
10.1% falcon/extension/src/
5.7% falcon/extension/test/
27.5% falcon/extension/
11.5% internal/falcon/match/
11.5% internal/falcon/
```

`matches.yaml`, untracked in the worktree, is Pranav's own and stays out.
