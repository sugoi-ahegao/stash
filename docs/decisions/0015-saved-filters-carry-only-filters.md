# 0015 — Saved filters carry only filters; how a list looks belongs to the page and device

Date: 2026-12-04 · Status: accepted

## Context
Upstream's saved filters also carry sort, direction, display mode, zoom and page size, so
loading one to narrow a list also rearranged it. The same blob is stored as a page's
default filter (`IUIConfig.defaultFilters`), which is server-wide, while a good view and
zoom differ between a phone and a desktop.

## Decision
Loading a saved filter applies its criteria and search only
(`ListFilterModel.applySavedCriteria`) and goes to page 1, and so does a list's default
filter. Every list's sort (with direction), view, zoom, page size and thumbnails are its
own: it remembers each change made on it, per device (`List/viewDefaults.ts`). The memory
is per `View`, a top-level page or a kind of detail tab: all studios share "studio →
scenes", which is apart from the Scenes page's and from the Studios page's. Until changed,
a list has its built-in defaults, except scenes lists, which start at created at, newest;
grid; zoom 4; 20 (a group's Scenes tab keeps the group's scene order). That includes the
`/landing` list.

Saving stores no more than loading takes: criteria and search. A page's default filter (the
star in the saved filter panel, [0017](0017-default-filter-follows.md)) is stored the same
way. `scripts/strip-saved-filters` removes the rest from what was saved before; it's a
one-off over GraphQL, since a fork migration may not touch upstream's tables. A first
version kept saving everything, for upstream and the front page, which left sorts in saved
filters that no list applied.

Remembered values are in plain `localStorage`, not the "interface" local forage that
holds `viewConfig`: they have to be there before the first query, and every
`useLocalForage` instance writes its own stale copy of the shared key back, so another
toggle could undo them. For the same reason the thumbnail toggle of every scene list moved
there from `viewConfig`. The hook was fixed later (its instances now share one value, in
`hooks/LocalForage.ts`); these stay in `localStorage`, which can be read synchronously.

## Consequences
- A front page (`/home`) row built from a saved filter now has the built-in sort and size,
  once that filter is saved or stripped. Renaming leaves a filter's stored fields alone.
- A `/landing` default's stored sort and view no longer apply.
- Sort and view stored in other existing default filters never applied: a list starts from
  its built-in or remembered ones.
- Only changes made on the page are remembered (`useFilterState`'s `setFilter`). Back and
  Forward put back what was remembered at the entry they go to
  ([0016](0016-back-undoes-list-changes.md)). A sort or view from the URL,
  such as a front page row's link, lasts for that visit.
- Those lists' URLs always name all of sort direction, view, zoom and page size. Upstream omits
  a value equal to its global default, which would mean something else on another device.
- A new `View` gets a memory by itself; `PAGE_DEFAULTS` is only for starting values.
- Thumbnail choices saved before the move aren't carried over; they read as hidden until
  toggled again.
- Two saved filters differing only in sort now look the same to the toolbar's button.
