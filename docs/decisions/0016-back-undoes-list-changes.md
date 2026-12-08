# 0016 — Back undoes changes to a list, all but card and page size

Date: 2026-12-04 · Status: accepted

## Context
Upstream writes every filter change to the URL with `history.replace`, so Back (on a phone,
the back gesture) leaves the list instead of undoing the filter just added.

## Decision
Criteria, search, loading a saved filter, page, sort field and direction (a reshuffle
included) and view each add a history entry. Card size and page size replace the current
one, and Back or Forward between entries of the same list keeps the present ones, though the
older URL names others (`List/filterHistory.ts`). Thumbnails aren't in the URL. A first
version left sort and view out too; on the phone, a Back that skipped over them read as
going too far.

Back is a real undo, so it also undoes what the list remembers
([0015](0015-saved-filters-carry-only-filters.md)): each entry records the sort and view
remembered while it showed, and Back or Forward puts those back. A first version remembered
whatever Back put on screen; that saved a sort that had arrived in a link (a link sorted by
rating, changed to title, Back: rating became the list's sort). The live filter also takes
the remembered values as they change, so a link that leaves view or page size out (a tag's)
uses the current ones, not those from when the list opened.

Corrections the app makes itself replace: the default filter, the random seed, clamping a
page past the end. So does paging in the lightbox, where Back means close.

One edit is one entry. A search is one from the field's first change until it loses focus,
since the 500ms debounce alone would add an entry at every pause; a filter's slider
(duration, age) is one for as long as nothing else changes (`settleEdit`). Undoing the edit
by hand (erasing the term, sliding back) pops that entry. Clearing the search with its ✕
cancels the debounced search still pending. A time window was the alternative; it would be a
number to tune.

The Edit filter dialog closes on Back or Forward: the list behind it changes, and Apply
would otherwise put the dialog's older filter back.

Back and Forward also return to where the page was scrolled (`List/scrollRestore.ts`),
once the entry's results are in; a fresh visit starts as before. Positions are kept in
memory as each entry is scrolled, not in its state: a reload forgets them. The table view
scrolls inside a box of its own, kept apart from the page's. The browser's own restoration
fires before an SPA has anything to scroll to. The router renders a cached list, effects and
all, before any listener added after it hears of a Back (a capturing `popstate` listener
included, as tried), so the list waits a frame before looking for its position.

A detail page's tab switch is an entry too (`pushTab`), so Back returns to the tab left,
with its filter. Deleting the item then leaves past every entry of that page
(`leaveDetailPage`), not just the last, which would be another view of the deleted item.
A gallery's own tabs still replace.

"Same list" is an id in the history entry's state, shared by an entry and those made from
it. A link to the same list starts without one, so Back from it restores that earlier URL
whole, sizes included and nothing remembered, as Back from any other page does.

## Consequences
- History holds one entry per step: leaving a list after much sorting and filtering takes
  as many Backs, or the nav bar.
- A new page size goes to page 1 in the same entry, as does clamping a page. Where that
  leaves it the same as the entry before, Back (and Forward) pass over it rather than appear
  to do nothing. A jump of several entries from the browser's history menu lands where it was
  sent.
- `useEnsureValidPage` must be given the current filter's own count, not the cached one.
- Anything new that sets a list's filter without the user asking must pass
  `{ replace: true }`.
