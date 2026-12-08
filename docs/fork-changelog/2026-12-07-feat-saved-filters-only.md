# Saved filters are only filters, one saved filter panel, and Back undoes list changes

**Merged:** 2026-12-07 · `feat/saved-filters-only` into `main-sugoi-ahegao` · 8 commits

## What changed

- Loading a saved filter changes only what's filtered (criteria and search). Saving it stores
  no more than that.
- Every list and detail tab remembers its own sort, view, card size, page size and thumbnails,
  per device. Scene lists start at newest created, grid, zoom 4, 20 per page.
- One saved filter panel in the toolbar and the sidebar: "No filter", then rows with a
  bookmark (overwrite), name, star (page default) and a ⋯ menu (rename, delete).
- Back undoes filters, search, page, sort and view, and detail-page tab switches, and returns
  to where the page was scrolled.
- A lightbox setting no longer reverts when a sidebar is toggled.

## How it works

Start at `List/viewDefaults.ts` (the per-list memory), `List/filterHistory.ts` (what pushes a
history entry), `List/scrollRestore.ts` and `List/SavedFilterPanel.tsx` with
`List/savedFilterDefault.ts`. See [07](../codebase/07-this-fork.md) and decisions
[0015](../decisions/0015-saved-filters-carry-only-filters.md),
[0016](../decisions/0016-back-undoes-list-changes.md) and
[0017](../decisions/0017-default-filter-follows.md). All UI; no server or schema change.

## Tried and changed

- Saving everything and ignoring sort on load was the first version. It left sorts in saved
  filters that no list applied, so saving now stores only criteria and search, and `/landing`,
  which had relied on its default's stored sort, got the same memory as other lists.
- Sort and view were first left out of Back; skipping over them read as going too far.
- The panel went through rounds: action trays under the row, a "Current filters" section with
  "Use as default", "Unsaved filter" rows, and a Linear-style edited base view (built, dropped
  before testing). [0017](../decisions/0017-default-filter-follows.md) has why.
- Scroll restore: taking the position in a capturing `popstate` listener didn't run ahead of
  the router, which renders a cached list before any later listener hears of a Back. The list
  waits a frame instead.

## Watch out

- Saved filters made before this still hold sort and view until
  `scripts/strip-saved-filters <port>` is run (try `--dry-run` first). It backs up to `.local/`.
- A front page (`/home`) row built from a saved filter has the built-in sort and size once
  that filter is saved again or stripped.
- Thumbnail choices made before aren't carried over: one more tap per list.
- The panel's bookmark overwrites in one tap.
- Not tested: deleting a performer, studio, tag or group after switching its tabs (it should
  skip past all of that page's history).
- One browser run of the scroll restore failed three cases that later runs never reproduced.

## Follow-ups

- A gallery's Images/Add tabs still replace the history entry.
- Seen, not from this branch: a `TypeError` in `ScenePlayer/markers.ts` on leaving a scene.

## Docs updated

- `docs/codebase/05-frontend-architecture.md`: what pushes and what replaces history, saved
  filter defaults.
- `docs/codebase/07-this-fork.md`: the saved filter panel, per-list memory, Back, the file map.
- `docs/decisions/0015`, `0016`, `0017` (new) and `docs/decisions/README.md`.
- `CLAUDE.md`, skills, READMEs: none needed; `scripts/strip-saved-filters` is a one-off,
  described in 0015.

## Commits

- feat(ui): saved filters carry only filters; each list remembers its look per device `bd68a9282`
  > Loading a saved filter (or a list's default filter) now applies only its
  > criteria and search text and goes to page 1; sort, view, zoom and per-page
  > stay. Every list and detail-page tab remembers its sort, view, zoom,
  > per-page and thumbnails per device under a key of its own (all studios
  > share one key per tab). Scene lists start at newest created, grid, zoom 4,
  > 20 per page; a group's scenes keep group order. Saving and the front page
  > are unchanged. Decision 0015.
- feat(ui): Back undoes list changes: filters, search, page, sort and view `d587f702c`
  > Card size and page size replace the history entry and stay put across Back.
  > See docs/decisions/0016-back-undoes-list-changes.md.
- feat(ui): one saved filter panel in toolbar and sidebar; the default star follows its saved filter `33ce3376a`
  > Toolbar popover and sidebar share SavedFilterPanel: No filter first, then
  > saved filters as bookmark · name · star · ⋯, then "+ Save current filters…".
  > A row is filled only when what's set is exactly it. The bookmark overwrites
  > in one tap; ⋯ pops up Rename and Delete. Exactly one star is always filled
  > (No filter's when the page has no default). A page's default copy carries
  > the saved filter's id and is rewritten or cleared with it (decision 0017).
- fix(ui): review fixes for Back and saved filters: Back restores the remembered sort, one slider edit is one step, empty saved filters aren't active `8f57ea0db`
  > - The live filter takes the list's remembered view/zoom/page size as they change,
  >   so a link leaving them out uses the current ones.
  > - Back/Forward put back the sort and view remembered at that entry, not what's on
  >   screen (a link's sort no longer becomes the remembered one).
  > - Clearing the sidebar search cancels the pending debounced search.
  > - The Edit filter dialog closes on Back.
  > - Duration/age slider pauses settle into one history entry.
  > - A history-menu jump of 2+ isn't passed over.
  > - A saved filter with no criteria or search is never active; an empty unlinked
  >   default is an unsaved default.
  > - Decisions 0015/0016/0017 and doc 07 updated.
- fix(ui): local forage instances no longer overwrite each other's changes `4b4c8c133`
  > Each useLocalForage instance wrote its own copy of the shared key back on its next render, so toggling a sidebar undid a lightbox setting.
- fix(ui): Escape in the saved filter name keeps focus in the panel `4d3a74c85`
- feat(ui): Back restores a list's scroll position; detail tabs are history steps `4384c02e1`
  > Deleting from a detail page leaves past all of that page's entries.
- feat(ui): saved filters store only criteria and search; /landing remembers its look `bf64f0da6`
  > scripts/strip-saved-filters removes sort and view from filters saved before.

## Footprint

```
39 files changed, 2449 insertions(+), 131 deletions(-)
5.1% docs/codebase/
10.2% docs/decisions/
7.6% ui/v2.5/src/components/List/Filters/
43.5% ui/v2.5/src/components/List/
12.8% ui/v2.5/src/components/
15.3% ui/v2.5/src/
```
