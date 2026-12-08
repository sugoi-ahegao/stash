# 0017 — One saved filter panel; a page's default filter is a copy that follows the saved filter it came from

Date: 2026-12-04 · Status: accepted

## Context
A page's default (`IUIConfig.defaultFilters.<view>`) is upstream's copy of a filter's
fields, with no name or id. Overwriting or deleting the saved filter it came from left it
as it was, nothing in the UI showed what the default was, and nothing cleared it.

## Decision
Keep the copy, and add `savedFilterId` to it when it is a saved filter
(`List/savedFilterDefault.ts`). In the saved filter panel:

- Exactly one row's star is always filled, since a page always opens on something: the
  default's, or "No filter"'s when none is set. An empty star moves the default to its row;
  a filled one clears it (writes `null`), back to "No filter", whose own filled star does
  nothing. Pranav asked for both: "something should always be the default" and "I should
  be able to untap a star".
- The saved filter that is the default has the filled star. It is the linked one while their
  search and criteria match, else any that match (defaults made before the link, or by
  upstream's UI). A default with no criteria and no search is only ever the saved filter
  it's linked to. A default that matches none is listed as "Unsaved default", which can be
  starred off, reset or saved as a saved filter, not deleted.
- Overwriting that saved filter (panel or filter dialog) rewrites the copy on every page
  that defaults to it. Deleting it clears those defaults, and the confirm says so.
- A star sets or clears the default at once. A default comes
  from a saved filter's star only: a "Use as default" button for the current, unsaved
  filters was tried and dropped (Pranav couldn't tell what it did). Save them first, then
  star them. An unsaved default made earlier, or by upstream's UI, still shows as above.

### The panel it lives in
Upstream's saved filters are a dropdown in the toolbar and a list in the sidebar, each with
its own menu and modals. Both are now one panel (`List/SavedFilterPanel.tsx`), in the
toolbar's popover and the sidebar's section, where everything happens in place:

- Rows: bookmark · name · star · ⋯. "No filter" always heads the list; "+ Save current
  filters…" ends it.
- A row is filled (and its bookmark red, as the toolbar's) only while what's set is exactly
  it, criteria and search; change anything and none is. Pranav: changed, "that's effectively
  a different filter".
- The bookmark overwrites that saved filter with the current filters in one tap, no confirm,
  with a toast. ⋯ pops up a menu with Rename (inline) and Delete (confirms inline).

Tried and dropped, round by round:
- Rename, delete and "Use as default" as a tray of pills under the row, opened by ⋯: he
  wanted the popup menu back.
- A "Current filters" section with Save new and "Use as default": he couldn't tell what
  "Use as default" did.
- "No filter" and "Unsaved filter" rows showing the state when no saved filter matched:
  unintuitive to him.
- Linear's model: the list always on a "base" view that can be edited (a row reading
  "• Edited" with Update and Revert, the toolbar "Name •", the base kept in history state,
  the top row named "All scenes"). Replaced with plain matching before it shipped.
- A floppy (save) icon on the right for the overwrite: now the bookmark, first in the row.

Not chosen: storing only an id. The copy keeps upstream's UI and `useDefaultFilter`
working unchanged, and allows a default that was never saved. Nothing to migrate.

## Consequences
- A saved filter overwritten from outside this panel and dialog (API, upstream's UI)
  doesn't update the copy, which then shows as "Unsaved default".
- Clearing or replacing an unsaved default loses it; there is no undo.
- The bookmark both shows what's set and overwrites in one tap, so a tap meant to switch
  filters replaces the saved filter instead. Kept as he asked; moving the overwrite into ⋯
  is the fix if that bites.
- Upstream's saved filter lists in `SavedFilterList.tsx` are left in place, unused, so
  upstream's changes to them merge cleanly but have no effect. Port any that matter to
  `List/SavedFilterPanel.tsx`.
