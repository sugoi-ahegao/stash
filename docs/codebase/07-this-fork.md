# 07 — This fork (`main-sugoi-ahegao`)

Everything that diverges from upstream `develop` on this branch, why it works the way it
does, and what's load-bearing if you build on it.

What changed and when is in [`FORK_CHANGELOG.md`](../../FORK_CHANGELOG.md), and each
merged branch's story (including what was tried and dropped) in
[`docs/fork-changelog/`](../fork-changelog/README.md). The current
size of the divergence is a command, not a number to copy here:

```bash
git diff --stat $(git merge-base HEAD upstream/develop)   # everything the fork changes
scripts/upstream-sync status                              # the upstream files it modifies
```

**The divergence is mostly frontend, but no longer exclusively.** The featured-group
lifecycle lives in `internal/api/scene_featured.go`, hooked into
`resolver_mutation_scene.go` by a few `// fork` call sites. View history adds GraphQL
schema, a store and one **fork migration** (`pkg/sqlite/migrations_fork/`, its own stream,
see doc 12). Two more files (`pkg/scene/generate/preview.go`, `pkg/ffmpeg/filter.go`)
change how previews are sized. Falcon is a server feature of its own
(`internal/falcon/`), with its own database and REST API.

Merging upstream is covered by doc 12 and `scripts/upstream-sync`. A rehearsal against 44
upstream commits had no server-side conflicts.

## What was added

```
  NEW  ui/v2.5/src/components/Landing/
         Landing.tsx           the /landing page
         FeaturedCarousel.tsx  the carousel + hold-to-reveal slide
         featuredPolicy.ts     the unlock budget, visibility and removal rules
         styles.scss           carousel styling
  NEW  ui/v2.5/src/core/featured.ts         custom-field names, isFeatured/withFeatured

  NEW  internal/api/scene_featured.go       reads the featured group setting; custom-field
                                           names, membership diffing, generate trigger

  NEW  ui/v2.5/src/core/forkConfig.ts       the fork's settings (featured group, golden tag,
       Settings/SettingsInterfacePanel/       view on hover), stored in the UI config;
         ForkSettings.tsx                     Settings > Interface > This Library
  MOD  core/config.ts, SettingsInterfacePanel.tsx   their keys, and the section's call site

  MOD  App.tsx, MainNavbar.tsx, List/views.ts    wire up /landing; / opens /scenes
  MOD  graphql/queries/scene.graphql             2 new queries
  MOD  internal/api/resolver_mutation_scene.go   `// fork` call sites: the featured
                                                 lifecycle on every scene update path
  NEW  internal/api/resolver_mutation_scene_view.go,   view history (Feature 4): store,
       internal/api/resolver_model_scene_viewed.go,  schema, filters, sorts, mutations,
       internal/api/loaders/dataloaders_viewed.go,   dataloaders, import/export/merge.
       pkg/models/repository_scene_viewed.go,        Each *_viewed.go file is the fork
       pkg/sqlite/scene_viewed.go,                   half of the upstream file it's
       pkg/sqlite/migrations_fork/1_*.up.sql,        named after
       pkg/sqlite/fork_migrate.go,
       internal/api/loaders/scene*view*_gen.go
  NEW  Scenes/sceneViews.tsx, core/viewed.ts,    the ways a view is recorded: page open,
       Scenes/MarkViewedButton.tsx               hovering a card, the eye button
  MOD  Scenes/SceneDetails/Scene.tsx,            call sites: useViewOnOpen, the golden and
       Scenes/Scenes.tsx, Landing/Landing.tsx    featured buttons, <ViewOnHover page=…>
  MOD  Scenes/SceneCard.tsx                      call sites: the eye button, useGoldenCard,
                                                 useDwellView
  MOD  SceneDetails/SceneHistoryPanel.tsx        View History beside play and O history
  NEW  SceneDetails/FeaturedButton.tsx,          featured and golden toggles on the scene
       SceneDetails/GoldenButton.tsx             page, each running its own update
  NEW  core/golden.ts, Scenes/GoldenCard.tsx,    golden cards (Feature 6)
       Scenes/golden-card.scss, Scenes/flames.png,
       ui/v2.5/scripts/build_flame_sprite.py
  NEW  Scenes/HoldToGenerate.tsx,               hold a scene card's thumbnail 5s to
       Scenes/hold-to-generate.scss               generate, with a fresh preview
  NEW  components/ThemeSwitcher.tsx,             theme switcher in the navbar: PB Blackhole
       utils/theme.ts, styles/themes/_pb.scss    (id pb, default) and Blueprint, per browser
  NEW  List/ThumbnailToggle.tsx                 thumbnail visibility toggle
  MOD  List/ListViewOptions.tsx,                 (Feature 2)
       List/FilteredListToolbar.tsx,
       hooks/LocalForage.ts,
       Scenes/SceneList.tsx, Scenes/styles.scss
  NEW  List/DisplayOptions.tsx,                 one toolbar button for display mode,
       List/display-options.scss                  card size, thumbnails and page size
  NEW  List/FilterChips.tsx,                   the scene list's filter as a row of
       List/filter-chips.scss,                    chips, in place of its sidebar, filter
       Scenes/SceneFilterChips.tsx                button and filter tags
  MOD  Scenes/SceneList.tsx,                     call sites: FilterChips, no sidebar;
       List/FilteredListToolbar.tsx               showFilterButton={false}; saved filters
                                                  first, naming the active one
  NEW  List/activeSavedFilter.ts                 which saved filter is shown
  NEW  List/ToolbarSearch.tsx,                  the toolbar's search bar, in place of
       List/toolbar-search.scss                   SearchTermInput there
  NEW  styles/_page-gutter.scss                  the page keeps its scrollbar's room
  NEW  Scenes/SceneResults.tsx,                 scene results stay while the next load,
       Scenes/scene-results.scss                  then arrive as a wave
  NEW  Scenes/SceneGrid.tsx,                    the scenes grid: zoom as cards per row,
       Scenes/scene-grid.scss                     in place of SceneCardGrid
  NEW  List/SteadyPagination.tsx,               the scene list's top pager, always there
       List/steady-pagination.scss                (PageCount exported from Pagination.tsx)
  NEW  Scenes/NoScenes.tsx,                     "No results" / "No scenes yet" in place
       Scenes/no-scenes.scss                      of an empty list
  MOD  List/SavedFilterList.tsx                  toggleLabel / toggleClassName props
                                                  (its lists are unused: SavedFilterPanel)
  NEW  List/SavedFilterPanel.tsx,                the saved filters, in toolbar and sidebar
       List/saved-filter-panel.scss
  NEW  List/savedFilterDefault.ts                a page's default filter and its saved filter
  NEW  List/viewDefaults.ts                      each list's remembered sort and view
  NEW  List/filterHistory.ts,                    Back undoes list changes and returns to
       List/scrollRestore.ts                      the scroll position
  MOD  hooks/LocalForage.ts                      instances of a key share one value
  MOD  utils/text.ts, criteria/criterion.ts,     relative date expressions in filters
       List/Filters/TimestampFilter.tsx
  MOD  pkg/scene/generate/preview.go,            previews at native resolution,
       pkg/ffmpeg/filter.go                       webp capped at 640 (was a hard 640
                                                  for both)
  MOD  MainNavbar.tsx, index.scss,               chrome: flat navbar, shorter slide
       Landing/styles.scss
  MOD  locales/en-GB.json, index.scss
  NEW  internal/falcon/, internal/manager/falcon.go,   Falcon: torrents to the Pi,
       components/Falcon/, falcon/                     copies back, the Edge extension
  MOD  internal/api/server.go, App.tsx,                its `// fork` call sites; go.mod
       MainNavbar.tsx, index.scss, en-GB.json          adds github.com/pkg/sftp
```

Six numbered features below, plus a handful of standalone tweaks. Take them one at a
time. (The theme switcher is only in the table above.)

## The fork's settings

Everything that ties a feature to something in one particular library is a setting, under
**Settings > Interface > This Library** (`ForkSettings.tsx`). They're stored in the UI
config, which the server can read too, and read through `src/core/forkConfig.ts`:

| setting (UI config key) | what it's for | unset means |
|---|---|---|
| Featured group (`featuredGroupId`) | the carousel's group (Feature 1); the server reads it too | no carousel, no featured button, nothing stamped |
| Golden tag (`goldenTagId`) | golden cards (Feature 6) | nothing is golden, no golden button |
| View on hover, landing (`viewOnHoverLanding`) | Feature 4 | on |
| View on hover, Scenes page (`viewOnHoverScenes`) | Feature 4 | off |

⚠️ An install that has never set them has no carousel or golden cards. Before the settings
existed these were constants (group `25`, tag `1414`), so a fresh production database needs
them set once.

---

## Feature 1 — The featured carousel

### The data model

There is no new schema. The feature is built entirely on **an existing Group** plus **two
custom fields** — exactly the "use the sanctioned extension surfaces" approach from doc 06.
Which group is the `featuredGroupId` setting (see *The fork's settings* above). The field
names are in `core/featured.ts` and again in `internal/api/scene_featured.go`, which must
agree:

```ts
export const FEATURED_ADDED_AT_FIELD = "featured_added_at";
export const FEATURE_UNLOCKED_AT_FIELD = "feature_unlocked_at";
```

The point of the group is your own workflow: you add a scene to it to have it come up in
the carousel, you watch it, and rating it is what says you're done with it, so a rated
scene leaves the group (the removal sweep below).

A scene's carousel state lives in its custom fields:

```
   featured_added_at    ISO timestamp   set when the scene joins the featured group
                                        → drives carousel ordering
   feature_unlocked_at  ISO timestamp   set when hold-to-reveal completes
                                        → absent/null means the slide is still frosted
```

### Lifecycle

```
   ┌──────────────────────────────────────────────────────────────────────┐
   │  A scene joins the "featured" group — scene page, bulk edit, or API  │
   └───────────────────────────────┬──────────────────────────────────────┘
                                   │  the SERVER diffs group membership
                                   │  before/after the update (see below)
                                   ▼
              stamps custom_fields.featured_added_at = now
              + queues a generate job for that scene
                (sprites, phashes, previews, covers, markers — no overwrite,
                 so the carousel always has a preview video to play)
                                   │
                                   ▼
   ┌──────────────────────────────────────────────────────────────────────┐
   │  /landing → FeaturedCarousel                                         │
   │    FindFeaturedScenes(groups INCLUDES <group>, per_page: -1)         │
   │    sort client-side by featured_added_at, then walk the list filling  │
   │    up to 10 slots, skipping expired unlocks and any locked slide       │
   │    beyond today's remaining unlock budget                              │
   └───────────────────────────────┬──────────────────────────────────────┘
                                   │
              ┌────────────────────┴────────────────────┐
              ▼                                         ▼
   ┌────────────────────────┐              ┌────────────────────────────┐
   │  Slide is LOCKED       │              │  Slide is UNLOCKED         │
   │  (no feature_unlocked_at)│            │  frosted glass removed     │
   │  frosted <SlideGlass/>  │             │  after 1s, preview video   │
   │  hold 2s to reveal ────►│             │  autoplays                 │
   └────────────────────────┘              └────────────────────────────┘
                                   │
                                   ▼
   ┌──────────────────────────────────────────────────────────────────────┐
   │  Removal sweep (lazy, on every carousel render)                      │
   │    shouldRemoveFromFeatured(scene):                                  │
   │      • scene has a rating          → remove (it served its purpose)  │
   │      • unlocked, unrated, > 7 days → remove (had its chance)         │
   │    → removes from group + deletes BOTH custom fields                 │
   └──────────────────────────────────────────────────────────────────────┘
```

### What the carousel actually shows

Three rules decide the slide list, and only one of them touches the database:

| rule | constant | effect | touches the DB? |
|---|---|---|---|
| locked-slide budget | `MAX_UNLOCKS_PER_DAY` = 3 | at most *n* **locked** slides, *n* = unlocks left today | no |
| `isUnlockExpired` | `UNLOCKED_VISIBLE_DAYS` = 2 | unlocked slide stops taking a slot | no |
| `staleUnratedRule` | `UNRATED_EXPIRY_DAYS` = 7 | scene leaves the featured group | yes |

**A slide you can't open isn't shown.** The carousel carries only as many locked slides
as you have unlocks remaining, so spending the day's budget empties the locked half of
the carousel rather than filling it with frosted teases. Already-unlocked slides are
unaffected — they stay for their `UNLOCKED_VISIBLE_DAYS` window.

That makes the steady-state size roughly
`MAX_UNLOCKS_PER_DAY × UNLOCKED_VISIBLE_DAYS` unlocked slides (6, by default) plus
whatever is left of today's budget, capped by `FEATURED_COUNT`. With the budget spent and
nothing unlocked recently, the carousel is empty and `/landing` renders only the scene
list below it.

⚠️ A side effect: `SlideGlass`'s `is-locked-out` state — the frosted "no unlocks left"
styling — is now **unreachable in practice**, because a slide you can't unlock isn't
rendered at all. The prop and CSS are kept as a safety net for the case where the budget
count and the visible list briefly disagree.

A slide you unlocked more than **2 days** ago disappears from the carousel but stays in
the group, so a rating arriving on day 3 still lands on a featured scene and still trips
`ratedRule`. Only at **7 days** unrated does it actually get dropped.

The visible list is built by walking the sorted group and filling `FEATURED_COUNT` slots
rather than slicing the first ten, so skipped slides **backfill** — an expired unlock
gives its slot to the next eligible scene rather than leaving a gap.

⚠️ The removal sweep iterates `consideredScenes` — every scene walked while filling those
slots, *including the ones skipped* — not the visible list. Filtering before the sweep
would leave a hidden slide with nothing to ever remove it, and it would sit in the group
past its 7-day expiry forever. If you change how the visible list is built, keep the
sweep pointed at the wider set.

Because skipped locked slides no longer stop the walk, in the steady state it runs to the
end of the group and the sweep covers **every** scene in it, not just the visible window.
That's better cleanup than before, but it also means a batch of newly-rated scenes fires
one mutation each on the next `/landing` visit. Fine at the group sizes this is built
for; it's another reason the unbounded `per_page: -1` query is on the rough-edges list.

To make the 3-day window remove the scene instead of merely hiding it, move
`isUnlockExpired` into `removalRules`; that makes `staleUnratedRule` dead, since a rated
scene is already removed on sight.

### Where the lifecycle is enforced

**This is server-side, and deliberately so.** It began as client code in
`Scene.tsx`'s `onSave()`, which meant it only ran when you edited a scene from its own
detail page. A **bulk edit** (`EditScenesDialog` → `bulkSceneUpdate`) is a completely
separate path and skipped it entirely — scenes added that way got no
`featured_added_at` stamp and no generation, so they either never appeared in the
carousel or appeared with no preview to play. Removals never cleared the fields at all.

`internal/api/scene_featured.go` now owns it. Its `featuredTracker` is hooked into **all
three** update paths in `resolver_mutation_scene.go` (`SceneUpdate`, `ScenesUpdate` and
`BulkSceneUpdate`) with a few `// fork` lines. Those are the paths that adding a scene to a
group by hand goes through. Creating, merging or importing a scene that is already in the
group doesn't stamp it; that isn't a way scenes get featured. The tracker reads the
featured group setting once per request, and with none set it does nothing. The single-scene paths call
`featured.sceneUpdate`, a wrapper around upstream's `sceneUpdate`. The bulk path calls
`featured.before` and `featured.after` around its loop:

```
   for each scene being updated, inside the txn:

     wasFeatured := sceneIsFeatured(scene)      ← featured.before: read BEFORE the update
     ... apply the update, then the input's own custom fields ...
     nowFeatured := applyFeaturedChange(scene, wasFeatured)     ← featured.after
                      │
                      ├─ joined  → custom_fields.partial{ featured_added_at: now }
                      └─ left    → custom_fields.remove[ featured_added_at,
                                                         feature_unlocked_at ]

   after the txn commits:
     featured.generate → generateForFeatured(newlyFeaturedIDs)   ← one job for the batch
```

Three details are load-bearing:

- **Membership is read before *and* after, not inferred from the input.** That makes it
  mode-agnostic: bulk `group_ids` arrives as a `BulkUpdateIds` with `SET`/`ADD`/`REMOVE`,
  and reading actual membership means none of that has to be re-derived.
- **`applyFeaturedChange` runs *after* the input's own custom fields are written.**
  A client sending `custom_fields: { full: {...} }` replaces the whole map; stamping
  first would be silently wiped.
- **Generation is queued after commit, and its error is logged, not returned.** The scene
  update has already succeeded by then; failing the mutation because ffmpeg is unhappy
  would be wrong.

⚠️ **Do not pass `PreviewOptions` to that generate job.**
`getGeneratePreviewOptions` (`internal/manager/task_generate.go`) starts from the
configured preview settings and overrides each one that is non-nil, so passing a pointer
to `0` for `PreviewSegments` yields *zero* segments — an empty concat list and a hard
ffmpeg failure:

```
[concat @ ...] No files to concat
error generating preview: error running ffmpeg command
```

The zeroes in `GenerateDialog.tsx:40-43` look like real defaults but are only initial
placeholder state — lines 74-88 overwrite them from server config before anything is
sent. Leaving `PreviewOptions` nil gets the configured values, which is what's wanted.

### The unlock budget

`MAX_UNLOCKS_PER_DAY` (`featuredPolicy.ts`) — currently `3`. Enforced by counting, not by
storing a counter:

```
   unlockedToday = CountScenesByCustomField(
                     feature_unlocked_at GREATER_THAN startOfToday()
                   ).count                       ← library-wide, survives reload
                 + unlockedThisSession           ← local, covers query-cache lag
```

That second term is the interesting bit, and it is **not** a plain counter.

`useSceneUpdate` evicts `sceneMutationImpactedQueries`, and `evictQueries` deletes cache
fields by *root field name*. Both carousel queries — `FindFeaturedScenes` and
`CountScenesByCustomField` — select `findScenes`, so evicting it for `FindScenes` takes
out both of ours as collateral, and both refetch. A naive `+ unlockedThisSession` counter
therefore double-counts every unlock the moment the refetch lands, spending the day's
budget at twice the stated rate.

So `unlockedThisSession` holds **scene ids**, not a count, and only the ones the group
query hasn't caught up with are added:

```
   pendingUnlocks = ids unlocked this session
                    ∩ scenes still in the group data
                    ∩ scenes whose feature_unlocked_at is still absent
```

Both queries are evicted by the same mutation, so once the group query shows the stamp,
the count query has it too. An id that has left the group entirely is dropped from the
in-session set — the library-wide count is authoritative for it.

Ids rather than a count is also what keeps the slide list stable: a scene unlocked in
this session reads as unlocked *before* its stamp lands, so spending an unlock doesn't
shrink the locked budget out from under a *different* slide and make it vanish mid-session.

⚠️ Counting *library-wide* rather than *within the group* is intentional: a scene can be
unlocked and then removed by policy, and it should still count against the day.

### Design notes worth preserving

- **Lazy enforcement.** There is no background job. Removal rules run in a `useEffect`
  when someone visits the carousel. `removedRef` (a `Set` of scene IDs) guards against
  firing the same mutation twice within a session, and the ID is removed from the set if
  the mutation fails so it can retry. Simple, and correct for a single-user app.
- **Extensible policy.** `removalRules: RemovalRule[]` — a scene leaves the group as soon
  as *any* rule matches. Adding a rule is a one-line append. The two tunables
  (`MAX_UNLOCKS_PER_DAY`, `UNRATED_EXPIRY_DAYS`) are called out at the top of the file —
which is what makes it easy to raise the limit temporarily while testing.
- **react-slick clone workaround.** `FeaturedCarousel` wraps each `<FeaturedSlide>` in a
  bare `<div key>`, because react-slick clones its direct children and injects inline
  `width`/`display` onto them. The comment in the source explains it; don't flatten that
  extra div.
- **Preview video discipline.** `preload="none"`, plays only when the slide is `active`
  **and** `revealed`, after `PREVIEW_DELAY_MS`, and rewinds to 0 on pause. Ten autoplaying
  video elements would otherwise be a real performance problem.
- **Slide pacing.** `SLIDE_DURATION_MS` (10s) and `SLIDE_TRANSITION_MS` (600ms) feed
  react-slick's `autoplaySpeed`/`speed`. The dwell timer pauses on hover and doesn't start
  until the transition finishes, so a slide is up for roughly the sum of the two. Keep
  `SLIDE_DURATION_MS` comfortably above `PREVIEW_DELAY_MS`, or the carousel advances
  before an unlocked slide's preview has started.
- **Custom field update modes.** Note the shapes used:
  `custom_fields: { partial: {...} }` to set one key (on unlock, and on the server when
  a scene joins the group) and `custom_fields: { remove: [...] }` to delete keys (the
  removal sweep, and the server when a scene leaves). Picking the wrong one silently
  clobbers unrelated fields — `{ full: {...} }` replaces the entire map, which is why the
  server stamps *after* applying whatever custom fields the request itself carried.

### Known rough edges

| | |
|---|---|
| ⚠️ | `per_page: -1` fetches **every** scene in the group, then slices to 10 client-side. Fine at current group sizes; it's an unbounded query as the group grows. Sorting server-side isn't possible today because the sort key is a custom field. |
| ⚠️ | Several `.catch(() => {})` swallow mutation failures silently — an unlock that fails to persist still looks unlocked until reload |
| ⚠️ | The generate job is fired and forgotten on featuring a scene — the error is logged server-side, but nothing retries, and the slide falls back to the screenshot with no preview. `overwrite` is unset, so a scene left with a broken preview by a failed run will be *skipped* rather than repaired on a later featuring; it needs a manual generate with overwrite on. |

---

## Feature 2 — Thumbnail visibility toggle

A Thumbnails Show / Hide control in the toolbar's display options popover that hides
scene grid thumbnails.

```
  SceneList.tsx        useShowThumbnails(view)  ← List/ThumbnailToggle.tsx; default hidden,
        │                                       remembered per view on this device
        ├─ className: "hide-thumbnails" on .item-list-container
        │       └─ Scenes/styles.scss does the actual hiding + hover reveal
        │
        └─ passes showThumbnails / onSetShowThumbnails down through
              FilteredListToolbar → DisplayOptions (List/DisplayOptions.tsx)
                 (the control shows only in the Grid display mode)
```

`DisplayOptions` is one button, showing the current mode's icon, that opens a popover
with everything about how the list is shown: the display modes as a segmented control,
the card-size slider (Grid and Wall), thumbnails Show / Hide as a second segmented
control (Grid), and Per page: the presets and Custom as a 4 × 2 grid of buttons, Custom
showing a size that isn't a preset and turning into a field in place when clicked
(Enter or blur applies, Escape cancels). It replaces upstream's `ListViewButtonGroup`
(mode buttons, slider, eye) and `PageSizeSelector` at their call sites in
`FilteredListToolbar`; `ListViewOptions.tsx` is left as upstream has it, and its
`ThumbnailToggle` eye button is no longer shown. `v g` / `v l` / `v w` / `v t` switch modes
and `+` / `-` still zoom (`useZoomKeybinds`).

The choice is stored with the rest of the list's look, in `localStorage` per `View`
(`List/viewDefaults.ts`), so it's per device and per list: the landing page, the Scenes
page and studios' Scenes tabs (all studios together) each remember their own. It's read
before the first query, so it isn't in the asynchronous interface local forage.

### Filter chips on the scene list

The scene list (`FilteredSceneList`, so also the scenes tabs of performers, tags, groups
and studios) has no filter sidebar, no filter button and no filter tags. Under the toolbar
is one row, `List/FilterChips.tsx`, with a chip only for each filter in use:

```
  [+ Filter ▾]  Clear  [Tags includes A, B ×]  [Rating ▾]  [<other criterion> ×]
```

- **+ Filter** lists the quick filters first, from `useSceneFilterChips`
  (`Scenes/SceneFilterChips.tsx`: the old sidebar's sections, Studio, Performers, Tags,
  Rating, Duration, Organised, Markers, Duplicated, Performer age and Folder; a studio's
  scenes have no Studio), then every other criterion option, A–Z. Filters in use aren't
  listed; their chip edits them.
- **A quick filter** picked there becomes a chip whose popover opens straight away, holding
  the same `Sidebar*Filter` the sidebar had, which sets the filter as you pick. The popover
  gives it a `SidebarStateContext` whose every section reads as open (so each editor needs
  a `sectionID`), and `filter-chips.scss` hides the section header. Closed with nothing
  picked, the chip goes.
- **Any other criterion** opens `EditFilterDialog` on it, picked from the menu or clicked
  as a chip.
- A set chip shows `criterion.getLabel()` and an × that removes it. **Clear** removes every
  criterion (not the search term).
- On a phone, + Filter and Clear share the first row and each set chip gets a full-width row
  of its own, its label centred and not truncated, lined up with the cards' edges
  (`filter-chips.scss`).

### Saved filters button

On every list's toolbar the saved filters dropdown comes first, before the search box (on a
phone, centred on a row of its own above it, so the buttons after the search fit on one
row: `toolbar-search.scss`), and
its button names the saved filter being shown, or reads "Saved filters" dimmed
(`SavedFilterPanelDropdown`'s `toggleLabel`). `useActiveSavedFilter`
(`List/activeSavedFilter.ts`) finds it: the saved filter that, loaded the way the panel
loads one, gives the same search and criteria. Sort, page, page size, display mode and
zoom don't count. Change the search or a criterion and it reads "Saved filters"
again: changed, it's a different filter, not that saved one. The bookmark, name and chevron are spaced by a flex gap, with the global
`.fa-icon` side margins zeroed, so the padding is even. The button is a fixed 12rem
(also 12rem on a phone) whatever the name, so the row doesn't shift when it changes; a longer
name is ellipsised.

### The saved filter panel

The toolbar's popover and the sidebar's "Saved filters" section are one component
(`List/SavedFilterPanel.tsx`), with the display options' popover surface and headings but no
trays. Saved filters come first (find, then the list), since switching is the common act;
"No filter" always heads the list (tap: clears criteria and search). A row is filled only
when what's set is exactly it: No filter when nothing is, a saved filter when its criteria and
search match (one with neither, only a stored sort, never counts: No filter does); change
anything and no row is. The last row,
"Save current filters…", names a new one in place. Each row has a bookmark first (filled
red, as the toolbar's, when the row is what's set; outlined otherwise; tapped, it overwrites
the saved filter with the current filters: one tap, no confirm, a toast; No filter and the
unsaved default keep its room empty so names line up), then the name (tap to load; the one
showing is also filled, red in the pb theme), the default star (on the right, so an empty
star doesn't read as "not applied"), and ⋯, which pops up a menu (a Dropdown,
`popperConfig` fixed so the scrolling list can't clip it, not portalled so the toolbar's
popover stays open) with Rename (the row becomes a name field) and Delete (confirms in the
row). Text follows the toolbar's 1rem
rather than the popover's 0.875rem, and hover fills the whole row (`saved-filter-panel.scss`).
Exactly one
star is filled: the page's default, "No filter"'s when none is set. An empty star moves the
default to its row; a filled one clears it (back to "No filter"), except "No filter"'s, which
does nothing. A default that is no saved filter (an empty one counts as saved only when it's linked to an
empty saved filter) gets an "Unsaved default" row (star, save
as, reset). Overwriting a default saved filter, here or in the filter dialog
(`useSaveFilterFollowingDefaults`), updates the default; deleting it clears it. Why:
[0017](../decisions/0017-default-filter-follows.md).

### Saved filters are only filters; every list remembers its look

Loading a saved filter (toolbar, sidebar or filter dialog) applies its criteria and search
and goes to page 1; sort, direction, view, zoom and page size stay
(`ListFilterModel.applySavedCriteria`). A list's default filter likewise supplies only
criteria and search. Saving and the star store no more than that;
`scripts/strip-saved-filters` removes the rest from filters saved before. A front page
(`/home`) row built from such a filter has the built-in sort and size.

Every list with a `View` (`List/viewDefaults.ts`) remembers each of
those changed on it, per device, in `localStorage` under `stash-list-view.<view>`. A `View`
is a top-level page or a kind of detail tab, so `/scenes`, `/studios` and studios' Scenes
tabs (`studio_scenes`) each have their own, and all studios share the last. Until changed, a
list has its built-in defaults, except the scenes lists in `PAGE_DEFAULTS`: created at,
newest; grid; zoom 4; 20 per page (a group's Scenes tab keeps the group's scene order). The
URL overrides for a visit, and such a list's URL always names sort direction, view, zoom
and page size. Why: [0015](../decisions/0015-saved-filters-carry-only-filters.md).

### Back undoes list changes

Criteria, search, loading a saved filter, paging, sort and view each add a history entry
(`List/filterHistory.ts`); card size and page size replace the current one, and Back leaves
them as they are. Each entry records the sort and view the list remembered while it showed,
and Back or Forward put those back. One edit is one entry: a search until the field loses
focus, a duration or age slider until something else changes. The Edit filter dialog closes
on Back. Back and Forward also return to the scroll position (`List/scrollRestore.ts`), and a
detail page's tab switch is an entry of its own. Why:
[0016](../decisions/0016-back-undoes-list-changes.md).

### Search bar

Every list's toolbar searches with `ToolbarSearch` (`List/ToolbarSearch.tsx`), not
upstream's `SearchTermInput`, which the sidebar still uses. It's the row's centrepiece:
a pill 3.5rem tall, centred between two equal-width sides (`.toolbar-end` holds the buttons after it), up to 60rem wide, with a magnifier, a
placeholder naming the list ("Search scenes…") and a `/` hint while empty. The row's
buttons are 3rem pills beside it, a group joined into one with a line between its buttons
(`toolbar-search.scss`).

- `/` focuses it with the term selected; **Enter** searches at once instead of waiting
  out the 500ms debounce; **Escape** clears the term, and a second press leaves the field.
- Focused, its border and icon take the accent, with a ring (pb: red, with a glow).
- On the scene list the row keeps room for the results count beside it (below). On a
  phone the bar gets a row of its own, under the saved filters' row.

**Suggestions (scene list only).** `ToolbarSearch` takes `suggestions`, passed through
`FilteredListToolbar`'s `searchSuggestions`; only `SceneList.tsx` sets it. While the field
is focused with 2+ characters, a dropdown under the pill lists matching studios,
performers and tags (`List/ToolbarSearchSuggestions.tsx`). It's UI-only: one query,
`FindSearchSuggestions` (`ui/v2.5/graphql/queries/search-suggestions.graphql`), runs
`findStudios`/`findPerformers`/`findTags` with `q`, 100ms after the last keystroke
(the server answers in ~50ms; Apollo shows only the latest term's answer, and the last
list stays up while the next loads).

- Each kind is fetched in tiers (name regex: exact, prefix, word start; then `q`, which
  takes aliases too), busiest first within a tier, and shows the first 5, zero-scene ones
  included. Studio counts and picks take in sub-studios (depth -1). Empty groups are skipped; no matches, no dropdown.
- A row shows the image (an icon when it's the default), the name with the term marked,
  and the scene count.
- Clicking a row (`filterBySuggestion`) starts a fresh filter of just that item: every
  other criterion (defaults too) and the term go; sort, page size, display and zoom stay.
  Its **+** (`addSuggestionToFilter`) adds it to the current filter instead: appended to
  the existing studios / performers / tags criterion, or a new one with the default
  modifier (studios: includes); one on "is null"/"not null" starts over. Either way the
  Its **−** (also `addSuggestionToFilter`) adds it as an exclusion: to the criterion's
  excluded items (moved there if it was included), the rest of the filter untouched; an
  "equals" criterion becomes "includes all" (only includes / includes all take
  exclusions). Each way the
  term is cleared; focus stays in the field, except on a touch screen or at phone width,
  where it leaves so the keyboard closes. A term with `%`, `_` or a `-word` skips the `q`
  tier (it can't escape LIKE wildcards) and uses the literal name tiers alone.
- Typing still drives the text search. **↓/↑** move through the rows (↓ also reopens a
  dismissed list); **Enter** picks the highlighted row (**Shift+Enter** adds it, **Alt+Enter** excludes
  it), or searches as before with none;
  **Escape** closes the list first, then clears, then leaves.
- The term reaches the scene list (500ms after the last key, as upstream) inside
  `startTransition`: re-rendering the list blocked the main thread for 1–1.5s in the dev
  build (long tasks up to ~240ms), so keys and the suggestions waited on it. A transition
  yields to typing (~0.3–0.5s, tasks under ~120ms); since it can commit
  after more is typed, `ToolbarSearch` skips syncing the field from a term it sent itself
  (`sentTerm`).
- The pill clips its contents (`overflow: hidden`) except while the list is open
  (`.suggestions-open`), since the list is positioned inside it.

### Play in the ··· menu

The scene list's toolbar has no ▶ button: `SceneList.tsx` doesn't pass `onPlay` to
`ListOperations`, and its Play operation has no `play-item` class, so it's the first item
in the ··· menu at every width. Upstream draws ▶ only while the page has items, so it
went and came back with every search and the row shifted.

### Results count in the toolbar

The scene list renders a second `PaginationIndex` ("1-40 of 2,740 (duration - size)")
right after `FilteredListToolbar`, in a zero-height `.toolbar-trailing` anchor. From a
1900px window up it's pinned to the right end of the toolbar row, on one line, and the copy
under the pager is hidden; narrower, it's the other way round, as upstream has it
(`filter-chips.scss`).

It stays put when you select: it isn't inside the toolbar, because with a selection the
toolbar becomes upstream's sticky pill, and anything positioned inside a sticky element is
placed against it. The toolbar found by `:has(+ .toolbar-trailing)` keeps one height in
both modes (3.5rem row plus padding), so the count's band doesn't move. The count takes no room in
the row, which stays centred on the whole toolbar. The count doesn't follow the pill when you scroll.

### Steady page width

`styles/_page-gutter.scss` gives `html` `scrollbar-gutter: stable`: the page always keeps
the scrollbar's room, so centred content doesn't shift when results stop or start needing
to scroll. React-bootstrap's modals pad `body` and the fixed navbar by the scrollbar width
when they hide the scroll (it reads `body.clientWidth < innerWidth`, which the gutter makes
always true); with the gutter kept, that padding would shift them, so the same file undoes
it with `!important` over the inline styles.

The plumbing is written generically — `ListViewOptions` and `FilteredListToolbar` take
optional props and render the button only when both are supplied — so other entity lists
can opt in by adding the same two props.

### Scene results arriving

`Scenes/SceneResults.tsx` and `scene-results.scss`, called from `SceneList.tsx`. When the
results change, the scenes on screen fade out and the new ones rise into their slots:

- `useResultsTransition` holds the scenes shown and a phase: **in** (showing), **out**
  (fading away), **gone** (away, for the moment before the swap). A change is the scenes'
  ids (in order) changing once the query has loaded; an update to the same scenes (a
  rating, a view, a selection) shows at once. The first load still shows upstream's
  spinner.
- **Loading:** the old scenes stay on screen, dimmed to 0.6 (after 150ms, so a quick load
  doesn't flicker), so the space is never empty.
- **Out:** once the new results are here, the old cards sink by 15% of their height and fade out together (200ms). At the
  same time the first 24 scenes' thumbnails and studio images load (`preloadImages`), and the swap waits for them,
  for at most 500ms from the results arriving. Those that made it are `img-preloaded`: eager, and
  rising with their cards without a fade of their own.
- **In:** the cards get their animation only as the phase moves from gone to in, so a new
  set plays the entrance without remounting anything. (Keying the wrapper by generation
  remounted the grid, which lays cards out at a default width until its
  `useContainerDimensions` has measured it, about 80ms in: the cards snapped to their
  real size partway through the rise.) The cards rise into their slots in one diagonal
  wave from the top-left corner: each moves up by its own height, growing from 85% to full size (450ms, going 8px past its slot and dropping back)
  while `clip-path` uncovers it from the slot's bottom edge, so it comes up through that
  edge rather than over the cards below.
- **The order** is measured before the first paint (`stagger`): each card gets `--i`, its
  place, which is its row plus its column; cards below the fold share the place after the
  last one on screen. The step is 75ms, shortened so the cards on screen all start within
  1.5s. Grid and wall cards rise;
  list rows only fade; the tagger fades in as a whole. The entrance's fill is `backwards`,
  so nothing stays applied to fight the cards' hover transforms.
- **Other thumbnails fade in once loaded.** Images in the results are hidden until loaded; one
  capture-phase `load`/`error` listener on the wrapper marks each `img-ready`, which
  fades it in to whatever opacity it would have (so `.hide-thumbnails` still hides them).
- With reduced motion nothing animates.

### Scenes grid: cards per row

`Scenes/SceneGrid.tsx` and `scene-grid.scss`, in place of upstream's `SceneCardGrid` in
`SceneList.tsx`. Upstream sizes cards in JS: `useContainerDimensions` measures the row
after the first paint (50ms debounced), and `useCardWidth` fits cards no wider than
`zoomWidths[zoom]`. Until it has measured, a new grid lays its cards out at that default
width and then snaps to the real one, which showed as a glitch partway through the
results' rise (on first load, and on switching views).

Here the zoom level is a number of cards per row, the same on any screen: zoom 0–5 is
6, 5, 4, 3, 2, 1 per row (`perRow`), capped at 4 on a tablet (below `lg`) and 1 on a phone
(`xs`). `SceneGrid` sets `--scene-cards`; each card is `flex: 0 0 calc((100% - (n - 1) ×
10px) / n)` in a wrapping flex row, so the browser sizes them before anything is drawn.
A wrapping row rather than grid columns, so `justify-content: center` puts a short last
row in the middle, as upstream's did. The 10px gap stands in for the cards' 5px margins.
The zoom value, `z=` in the URL and saved filters, and the zoom keys are unchanged; the
wall view still reads zoom as row height. A plugin patching `SceneCardGrid` no longer
reaches the scenes list. Only the scenes list; other lists keep upstream's grid.

### Pager always there

`List/SteadyPagination.tsx`, the scene list's top and bottom pagers in place of upstream's
`Pagination` there. Upstream's renders nothing for one page and a button per page for two
or three, so the cards below jumped as a search's result count changed. This one is always
« < N of M > in the compact form (upstream's `PageCount`, exported for it): "1 of 1" with
everything disabled for one page, "0 of 0" for none. The count comes from the cached
result, so it holds while a search loads; during the very first load the pager keeps its
room but is hidden. The bottom pager is pinned to the bottom of the window, with a
constant-height space under the cards to keep them clear of it, so it stays put however
many results there are. Scenes only.

### No scenes says so

`Scenes/NoScenes.tsx`, shown inside `SceneResults` in place of the cards once a load comes
back empty (not in the tagger, which has its own panel, as upstream). "No results"; or,
on the main scene list (no `filterHook`) with no search term and no filters, an empty
library: "No scenes yet. Scan a library folder in Settings → Tasks", linking there. The
strings are `search_filter.no_results`, `no_scenes_yet`, `no_scenes_yet_hint` and
`settings_tasks` in `en-GB.json`.

### Bulk edit mode toggle

In the pb theme (`styles/themes/_pb.scss`), the Overwrite / Add / Remove toggle in the
bulk edit dialogs (`.button-group-above`, `Shared/MultiSet.tsx`): the modes not chosen are
grey, the chosen one solid red with white text. Before, all three were red and the chosen
one took the bright hover red, the glow and `.btn.active`'s pink text, so it read worst.

---

## Feature 3 — Relative date expressions in timestamp filters

Lets you type `today - 30 days` into any timestamp filter instead of an absolute date.

```
  utils/text.ts                    resolveRelativeDate(input): Date | null
        │   /^(today|now|yesterday|tomorrow)\s*(?:([+-])\s*(\d+)\s*(unit))?$/i
        │   units: day|d, week|w, month|mo, year|y  (singular/plural)
        │
        ▼
  criteria/criterion.ts            TimestampCriterion.transformValueToInput()
        │   tries resolveRelativeDate FIRST, falls back to the existing
        │   ISO-format regex — so absolute dates keep working unchanged
        ▼
  List/Filters/TimestampFilter.tsx placeholder hints show the syntax
```

**The expression is stored as written and resolved each time the query is built**
(`TimestampCriterion.transformValueToInput` calls `TextUtils.resolveRelativeDate`), so a
saved filter for `today - 30 days` stays relative: it means 30 days before today, whenever
it runs. `today` is midnight, not the current time.

⚠️ The hint string in `TimestampFilter.tsx` is a hardcoded English literal, not an i18n
message. It should move to `locales/en-GB.json` before this goes anywhere near upstream.

---

## Feature 4 — View history, apart from play history

A **view** means the scene was surfaced to you. A **play** keeps upstream's meaning: the
player ran past `minimumPlayPercent`. Why they're separate:
[decision 0004](../decisions/0004-views-apart-from-plays.md). (Until 2026-09-21, opening
a scene recorded a *play* and the player's own increment was disabled. That's gone.)

```
  Scenes/sceneViews.tsx
    useViewOnOpen                  page opened: effect keyed on scene.id, guarded by a
                                   ref (StrictMode fires once)
    ViewOnHover + useDwellView     cursor on a card for hoverViewDelay (3 s), once per
                                   card, on the pages whose setting is on. Landing.tsx and
                                   Scenes.tsx wrap their lists in <ViewOnHover page=…>
  Scenes/MarkViewedButton.tsx      the eye button: marked by hand. Shut (eye-slash)
                                   until the last view falls on today, open after;
                                   opens on click, not on the server's reply;
                                   inert while open
    useMarkScenesViewed            "Mark page as viewed" (or "…selected…") in a scene
                                   list's operations menu, so the Scenes and landing
                                   pages: one scenesAddView(ids), optimistic,
                                   skipping scenes already viewed today
        │      all of them off when the player's "track activity" setting is
        ▼
  sceneAddView(id) / scenesAddView(ids)  ──►  scenes_viewed_dates   (fork migration 1)
                         view_history · view_count · last_viewed_at on Scene,
                         filters + sorts, sceneDeleteView / sceneResetViewCount

  ScenePlayer/ScenePlayer.tsx      incrementPlayCount  ──►  scenes_view_dates (upstream's
                                   PLAY history, despite the name)
```

⚠️ **The names cross over.** `viewedDateManager` / `scenes_viewed_dates` is VIEW history.
Upstream's `viewDateManager` / `scenes_view_dates` is PLAY history.

- The migration seeded view history from play history once. After that they're
  independent.
- `useSceneAddView` doesn't evict list caches by default, because a refetch would replace
  the grid under the cursor. Pass `true` where a list should refresh.
- Hovering records views on the landing page by default and on the Scenes page if its
  setting is on. Cards anywhere else (a performer's scenes, the scene page's queue) never
  do, because nothing wraps them in a `ViewOnHover`.
- `SceneHistoryPanel` shows View History beside play and O history, with its own add,
  delete and reset.

---

## Smaller changes

These aren't features so much as one-line decisions, but each one is easy to revert by
accident during a rebase, so they're written down.

### Preview resolution — 640, now the scene's own

Upstream scaled every preview chunk to `scale=640:-2` and pinned `-level 4.2`. That was
sized for grid thumbnails; the carousel plays a preview full-bleed at `96vh`, where 640
is visibly soft.

`previewVideoChunk` now applies **no scale filter at all**, so a preview is generated at
the scene's own resolution — 4K in, 4K out; 720p in, 720p out. An intermediate cap was
tried first and rejected: any fixed number either upscales small sources or throws away
detail on large ones, and the display surface is a full-bleed carousel on whatever
monitor the user has.

⚠️ **`-level 4.2` had to go with it.** H.264 level 4.2 tops out around 1080p. Left in
place on a 4K encode, x264 warns three times and stamps the level anyway:

```
frame MB size (240x135) > level limit (8704)
DPB size (4 frames, 129600 mbs) > level limit (1 frames, 34816 mbs)
MB rate (810000) > level limit (522240)
$ ffprobe … → High,3840,2160,42
```

A 4K file declaring level 4.2 is non-conformant, and hardware decoders size their
buffers from that declaration. Omitting the flag lets x264 derive it — measured: 5.1 for
4K, 4.0 for 1080p, 3.0 for 640×360.

**The animated webp keeps a cap.** `previewVideoToImage` scales to
`scenePreviewImageMaxWidth` = 640 via `ScaleMaxWidth`, which emits

```
scale=min(640\,iw):-2
```

so it never upscales either. That file is the grid card's hover thumbnail — a 4K lossless
animated webp would be enormous for something rendered a few hundred pixels wide. It is
also only produced when image previews are explicitly requested (a scan option, or
`imagePreviews` in the Generate dialog); the featured-group job omits it.

The comma in that filter is escaped because `VideoFilter.Append` joins filters with
commas — same convention as the existing `Select` helper. `min()` is evaluated by ffmpeg
rather than in Go specifically so the input dimensions don't have to be plumbed down
through `PreviewVideo`, which is only handed a duration.

Costs to know:

- Generation is much heavier on large scenes — 4K is 36× the pixels of 640, and previews
  are encoded at `-crf 21`, which is constant *quality*, so the bitrate rises to match.
- Preview files grow accordingly, for **every** scene generated from now on.
- Existing previews are **not** regenerated. The library stays mixed until scenes are
  re-generated with `overwrite` on, and the featured-group job leaves `overwrite` unset,
  so featuring an old scene will *not* upgrade its preview.

⚠️ The **encoding preset** now matters more than anything else here. `veryslow` at 4K is
roughly an order of magnitude slower than `medium` for a few percent of file size, on a
throwaway derived file. If generation time becomes the problem, drop the preset in
**Settings → System → Preview Generation** first.

⚠️ Marker previews are unaffected: `markerPreviewWidth` (`marker_preview.go`) is its own
constant, still `640`. So are the two marker-duration settings in that panel.

### Navbar blends into the page

`MainNavbar.tsx` drops `bg="dark"` from `<Navbar>` and `bg-dark` from `<Navbar.Collapse>`;
`index.scss` gives `.top-nav` `background-color: $body-bg` instead. Bootstrap's
`.bg-dark` is a slightly different shade from the page background, which read as a
separate strip sitting on top of the landing page's full-bleed carousel.

Both halves are needed — the collapse element paints its own background on mobile
widths, so leaving `bg-dark` there reintroduces the strip in the expanded menu only.

### Navbar shows icons only below 1700px

From `xl` (1200px, where the full bar appears) to 1700px, the menu entries are icons
alone (`styles/_navbar-fit.scss`), named by each button's title (`MainNavbar.tsx`). With
the fork's extra entries and buttons the labelled bar needs about 1650px, and below that
Settings, the theme switcher and Help sat off screen, where nothing can scroll to them. A
new menu entry or utility button raises that width: recheck 1700.

### Carousel slide height — `105vh` → `96vh`

`.featured-slide` in `Landing/styles.scss`. `105vh` deliberately overflowed the viewport
so the slide never showed a seam; `96vh` instead leaves the top of the next section
visible as a scroll affordance. Anything at or above `100vh` will hide it again.

### Hold a scene card to generate

Pressing and holding a scene card's thumbnail for 5 seconds (`holdDuration` in
`Scenes/HoldToGenerate.tsx`) generates for that scene. It works wherever `SceneCard` is
used: the Scenes page, a group's scenes, a performer's, the landing page. The pointer can
wander anywhere over the card mid-hold (the press is followed on the window, and the
browser's own link drag is held off); leaving the card, releasing early, or selecting cards
cancels it. Letting go before the dial
appears (`revealDelay`, 350 ms, a little under the platforms' long-press threshold, so a
slow click is still a click) opens the scene. Once the dial is showing, letting go is a hold
given up on: the ring drains back from where it got to and fades, and nothing happens. Its
click is swallowed, like the one that ends a completed hold.

It queues two jobs, preview first so it runs first:

1. the preview (and the webp, if the generate defaults make one) **with overwrite**, its
   segments slid to new positions;
2. everything else the generate defaults (Settings → Tasks → Generate) turn on, without
   overwrite, so it only fills in what's missing.

**Why the preview comes out different.** Segment *i* starts at
`excludeStart + i × step`. `slidPreviewOptions` adds a random part of a step to
`previewExcludeStart` and takes the same amount off `previewExcludeEnd`, so the step stays
the same and every segment moves. The end can go negative: the server only subtracts it
(`getStepSizeAndOffset` in `pkg/scene/generate/preview.go`). The slide is capped so the
last segment still ends before the video does. A scene too short for segments gets one
whole-scene preview, which nothing can slide, so it comes out the same.

The preview's URL doesn't change, so a card that has already loaded it would keep the old
one. When the preview job finishes, `bumpPreviewVersion` gives the scene a new version, and
every card showing that scene adds `?v=N` to the URL and remounts its preview. The
parameter isn't `t`, because `t` makes the server mark the response immutable.

After the blast, a glowing gear stays in the middle of the thumbnail until the preview job
is done: dim and turning slowly while it's queued, faster once it runs. Then it becomes a
check, or a cross if the job failed, and fades.

The animation's colours are `--hold-*` custom properties: Blueprint's by default, pb's
from `styles/themes/_pb.scss`, which also fades out pb's on-thumbnail title during a hold so
it doesn't cover the badge.

---

### New-version notice

A fork build's commit hash never matches a release's, so upstream's check would always say
"new version". Fork builds instead compare release numbers (`internal/api/fork_version.go`):
`git describe` puts the last upstream release the build includes at the front of its version
(`v0.32.0-8-g…`), and that's compared with GitHub's latest full release. The answer is
`LatestVersion.update_available`, used by Settings → About, the startup log and the navbar
badge (`UpdateBadge.tsx`, which remembers it for 6 hours per build to spare GitHub's
anonymous rate limit). `scripts/upstream-sync` fetches the `v*` tags that makes possible.
About has no Download button: it would replace the fork with stock stash.

## Feature 5 — Collections (removed)

There was a Collections display mode for the scene list: one row of scene cards per intake
folder, `/landing` opened in it. It has been taken out entirely, along with its
`collectionsFolder` setting and the `defaultDisplayMode` option it threaded through the list
filter. Its number is kept so the other features keep theirs.

⚠️ `DisplayMode` value `4` was Collections. Saved views and URLs (`disp=4`) may still hold
it, so `ListFilterModel` drops any mode the list doesn't offer (`offeredDisplayMode`) and
`types.ts` keeps `4` unused. Don't reuse it.

---

## Feature 6 — Golden cards

A scene tagged with the golden tag (the `goldenTagId` setting) is a favourite of
favourites, and its card burns: charred card stock, a burning rim, hand-drawn flames
licking up over the thumbnail, and sparks.

```
  core/golden.ts             isGolden / withGolden, goldenActivationDelay (1 s)
  Scenes/GoldenCard.tsx      useGoldenCard(scene): the card's class, its fire layers
                             (SceneFire) and the hover handlers that wake it
  Scenes/golden-card.scss    all of the look and the animation
  Scenes/flames.png          the flame sprite strip: ten frames
  ui/v2.5/scripts/build_flame_sprite.py   builds flames.png from the source sheet
  SceneDetails/GoldenButton.tsx           the toggle on the scene page
```

- **A golden card is an ordinary card until it's woken.** It wakes after the cursor has
  rested on it for `goldenActivationDelay` and then stays awake for as long as it's on
  screen. Idle golden cards animate nothing, which is what keeps a screen of them cheap.
- The layering is by z-index, not DOM order, so `SceneFire` can be passed to `GridCard` as
  one `decorations` element. The comment at the top of `golden-card.scss` lists the layers.
- The flames are a sprite strip stepped through with `steps()`, not tweened, and they are
  revealed with a clip rather than scaled, because a hand-drawn flame doesn't survive being
  stretched.

---

## If you're taking this upstream

Read the "Project norms" section of doc 06 first. Against Stash's stated design vision:

- **Feature 3 (relative dates)** is the most upstreamable — small, general, improves an
  existing filter. Needs the i18n fix and tests.
- **Feature 2 (thumbnail toggle)** is plausible — but expect a request to persist it in
  UI config and to apply it consistently across entity lists rather than scenes only.
- **Feature 1 (featured carousel)** is the hardest sell as core: it's opinionated,
  library-specific, and the docs explicitly say superfluous features should be
  "considered for third-party plugins instead". Most of it is *already* written the way a
  plugin would be — group + custom fields + UI only, no schema — so porting it to the
  plugin API (`PatchComponent`, `registerRoute`, the group ID already in `IUIConfig`) is
  a realistic path rather than a rewrite. The exception is the server-side lifecycle in
  `internal/api`; the plugin-API route would put that logic behind a `SceneUpdatePost`
  hook instead.
- **Feature 4 (view history)** leaves upstream's play semantics alone, which makes it
  far more upstreamable than the play-on-open it replaced. It is real schema, though: a
  table, filters, sorts and mutations. Upstream would want the migration in its own
  stream, and the landing-page dwell is fork-specific.
- **Native-resolution previews** are not upstreamable as-is — they change generation cost
  and disk usage for every install. Upstream would want a preview-width setting alongside
  `previewPreset` and the segment options, defaulting to the current `640`.
  `ScaleMaxWidth` is a small general-purpose helper and would go on its own, and the
  `-level 4.2` removal is a straight **bug fix** worth sending upstream regardless: it
  produces non-conformant files for any source above 1080p, at any preview width.

## Rebasing onto upstream

Don't rebase. Merge, with `scripts/upstream-sync` (doc 12), so resolved conflicts stay in
history. The files most likely to conflict, in order:

```
  ui/v2.5/src/components/Scenes/SceneList.tsx        large, actively developed upstream
  ui/v2.5/src/components/List/ListViewOptions.tsx    ditto
  ui/v2.5/src/components/ScenePlayer/ScenePlayer.tsx large, actively developed upstream
  ui/v2.5/src/components/Scenes/SceneCard.tsx       hook and button call sites, the
                                                     preview's has-preview class
  ui/v2.5/src/components/Scenes/SceneDetails/Scene.tsx   conflicted in the rehearsal
                                                     (import list, keep both sides)
  ui/v2.5/src/models/list-filter/criteria/criterion.ts
  ui/v2.5/src/App.tsx, MainNavbar.tsx, locales/en-GB.json   small, mechanical
  pkg/scene/generate/preview.go                      a removed scale filter, a removed
                                                     -level flag and one ScaleMaxWidth
                                                     call; an upstream change here will
                                                     look like a clean take of theirs —
                                                     re-check all three
  pkg/sqlite/scene.go, scene_filter.go,              view history: the sort and filter
    pkg/scene/{import,export,merge}.go,              cases, the store's embedding, and
    internal/api/loaders/dataloaders.go,             the loaders' fields; the rest is
    pkg/models/repository_scene.go,                  in the *_viewed.go files
    graphql/schema/types/scene.graphql
  internal/api/resolver_mutation_scene.go            `// fork` call sites only
  pkg/ffmpeg/filter.go                               new helper, appended near ScaleWidth
  internal/api/server.go, go.mod, go.sum             Falcon's mount line and its one
                                                     dependency (pkg/sftp)
```

`pkg/stashbox/graphql/generated_models.go` is upstream's copy. Take theirs on every
merge, and don't regenerate it in the fork: it's generated from stashdb.org's live
schema, so a regeneration here is churn.

Everything under `components/Landing/`, plus `internal/api/scene_featured.go`, the
`*_viewed.go` files, `internal/api/resolver_mutation_scene_view.go`,
`pkg/sqlite/fork_migrate.go` and `pkg/sqlite/migrations_fork/`, is new files and will never
conflict.

⚠️ `internal/api/scene_featured.go` and `ui/v2.5/src/core/featured.ts` both name the two
custom fields. Change one and you must change the other. The group ID itself is one
setting both sides read.

## Loop rating and the loop generator

`/loops` shows two short hard-cut loops and records which Pranav prefers; the picks fit a
small taste model (`pkg/looprating/model.go`). Its design and storage are in
[decision 0009](../decisions/0009-loop-rating-storage.md); this is the map.

- **Storage:** `loops.sqlite` next to Stash's database, opened by `pkg/looprating/db.go`,
  numbered steps in `pkg/looprating/schema/` (1-5: candidates and picks, pick timing,
  detector versions, batches, returning scenes). Not Stash's schema, not `migrations_fork/`.
  Clips live in the **loops folder** (UI config `loopsFolder`), paths stored relative to it.
- **Resolvers:** `internal/api/resolver_fork_loop_rating.go`, schema
  `graphql/schema/types/fork-loop-rating.graphql`. `loopCandidatesImport` reads
  result.json files under the loops folder (`pkg/looprating/import.go`, one or two
  levels deep, so both the prototype's `out2/<scene>/` and the generator's
  `generated/<oshash>/` work). `loopRatingImportData(path)` merges another loops.sqlite
  (`pkg/looprating/importdata.go`), which is how dev's picks reach production.
- **Batches** (`pkg/looprating/batches.go`): pairs come only from the active batch of
  scenes; a clip retires after `loopsMaxShows` showings; the next batch opens when fewer
  than 5 pairs remain; a scene can return after `loopsReturnAfter` batches. Settings are UI
  config, tuned on `/loops` (`LoopBatchControls.tsx`).
- **Generator plugin** (`plugins/loop-generator/`, a Stash raw-interface plugin): Start
  runs the task `Generate loops`, Stop (`loopGeneratorStop`) writes `generated/stop.flag`
  and the run exits after its scene. Scenes are random among those with an O counter of 1
  or more. NudeNet runs on the GPU (onnxruntime-gpu), clips encode with NVENC, analysis
  decode is on the CPU unless the task arg `decode: gpu` is given. It registers a detector
  version at each run start (`loopDetectorVersion`) and stamps every candidate with it. Its
  README has the Windows venv setup. It runs only in production: dev and worktrees have no
  `python_path`, so generation fails there
  ([11 production & dev](11-production-and-dev.md), "Loop generation is production-only").
- **Shipping the plugin:** `scripts/prod ship` doesn't copy it. `scripts/prod plugins`
  copies `plugins/` into production's `plugins_path`; the venv, `python_path` and the loops
  folder are one-time Windows-side setup.

## Falcon: torrents from the browser to the library

An Edge extension sends magnet links and `.torrent` downloads to qBittorrent on the Pi,
through Stash. When a torrent has finished, `/falcon` copies it to this PC if Pranav picked
a destination, checks it, moves it into the library and scans it. Why it's shaped this
way: decisions [0010](../decisions/0010-falcon-built-into-the-fork.md) (built in),
[0011](../decisions/0011-falcon-own-database.md) (own database) and
[0012](../decisions/0012-falcon-own-copy-runner.md) (own runner). **The API contract is
[`falcon/README.md`](../../falcon/README.md)**: every route, the JSON and the settings.
The extension is in [`falcon/extension/README.md`](../../falcon/extension/README.md).
This section is the map.

```
  Edge extension ─► POST /falcon/api/add ─► qBittorrent (Pi), into <savePathBase>/<today>
                                                 ▲ poll every 30 s
  /falcon page   ─► copy, or plan a copy ──► runner: SFTP into staging (resumable)
                                               ─► verify: size + SHA-256 vs the Pi's
                                               ─► video check: ffmpeg decodes each video
                                               ─► rename into final ─► Stash scan of it
```

- **Server** (`internal/falcon/`): `service.go` (add, poll, start and pause a copy, the
  phases in `runCopy`), `runner.go` (the queue), `qbit.go`, `sftp.go` (the Pi's host key
  is pinned on first connect), `verify.go`, `videocheck.go` (a port of
  `scripts/video-check`), `plans.go` (copies picked before a torrent finishes),
  `sweep.go`, `destination.go`, `settings.go`, `store.go`, `handler.go`.
- **Wiring:** `internal/manager/falcon.go` opens `falcon.sqlite`, starts the service and
  gives it Stash's scan, library paths and ffmpeg. The scan generates covers, phashes,
  previews and sprites from Falcon's own `generate` setting (all on by default,
  "Generate for new videos" on its settings page) for just the imported files; the rest of
  its options are the Tasks page's (`falconScanOptions`: UI config `taskDefaults.scan`,
  else `defaults.scan_task`). Not the Tasks page's four: Stash's scanner re-runs an
  unchanged file's handlers when an enabled output is missing (`pkg/file/scan.go`,
  `isHandlerRequired`), so previews on there means previews for the whole library.
  With `identify` on (the default), `internal/manager/falcon_identify.go` queues an
  Identify job after the scan (the job queue is serial, so it runs after it) that looks
  up the scene IDs under the final path and runs `IdentifyJob` on only those; none
  found means no Identify, since an unscoped one covers the whole library. Options: the
  saved Identify defaults, else every stash-box with the dialog's default options. `internal/api/server.go` mounts
  `/falcon/api` behind Stash's login, which leaves `/falcon` to the UI.
- **UI** (`ui/v2.5/src/components/Falcon/`): the page, its settings and a fetch client
  (`api.ts`). No GraphQL.
- **Library search** ("do I already have this?"): in the extension's floating panel, not on `/falcon`
  (`falcon/extension/src/components/search.jsx`). A release-style name in, ranked scenes out, each with chips saying why. `internal/falcon/match/` reads the input
  by Stash's own studio names, aliases and home-page domains, performer names and aliases,
  and any date layout, so brackets and word order don't matter; studios match their parents
  and sub-studios, and titles only ever add points. "Very likely" needs more than points
  (`certain` in `rank.go`): a date, title or code besides one other kind of evidence.
  `internal/manager/falcon_match.go` reads the library with plain queries on each search
  (about 0.1 s at 4,000 scenes). Weights: `tuning.go`'s defaults, overridden by the sliders on
  the extension's bench tab, `falcon/extension/src/bench-page.jsx` (falcon.sqlite `match_tuning`). Change a default only when Pranav says
  to adopt tuned values. That tab's test bench ranks saved cases (Pranav's,
  from "This one" on a result, and generated ones) against the current weights.
- **Destinations** are a name, a staging folder and a final folder. Final may contain
  `<date>`, the day the torrent was added to qBittorrent, matching the Pi's dated folders.
  The move is a rename, so both must be on one drive, and final must be inside a Stash
  library for the scan to import anything. The settings page warns about both.
- **Nothing copies on its own** unless a default destination is set. A copy starts from a
  click, or from a destination planned beforehand: picked on the page or in the
  extension's toast (a torrent already on the Pi is reported, not re-added; the toasts
  link to `/falcon?hash=…`, which scrolls to that torrent), or the default (`defaultDestination`), which `plans.go` plans for
  every torrent that hasn't finished and has no plan (never for ones already finished,
  so setting it doesn't copy the backlog). Default plans (`source: "default"`) follow the
  setting; "No copy" with a default set leaves a `none` plan so it doesn't come back.
- **Any torrent, whole.** Every file is copied and verified (nested folders, pictures,
  empty files); every video is checked; a torrent with no video skips the check
  (`videoCheck: "skipped: no videos"` on the copy) and still moves and scans.
- **Copy speed limit** (`copySpeedLimit`, MB/s): one limiter on the Service shared by all
  running copies (`throttle.go`), applied in the SFTP copy's writer through its context.
- **A check that fails stays in staging.** A hash mismatch deletes that file so a retry
  copies it again; a video that doesn't decode waits for Move anyway or Delete staged
  copy.
- **Deleted in qBittorrent means gone from Falcon** (`sweep.go`), after two successful
  polls in a row miss it: its plan, a running copy and its staged files. A copy already in
  the library only loses its row. Failed or empty polls never count.
- **The logo** is `falcon/extension/icons/falcon.svg`, used at every size. `make-icons.py`
  beside it draws the extension's PNGs and writes `falconIcon.ts`, the UI's icon. Never
  edit those outputs.

Tests: `go test -tags "sqlite_stat4 sqlite_math_functions" ./internal/falcon/` (a fake
qBittorrent, an in-process SFTP server, a fake Stash) and
`pnpm --dir falcon/extension test` (not part of `scripts/check`).
The extension's pages are React and shadcn/ui, built into `falcon/extension/dist/`,
which is what Edge loads. Neither `scripts/check` nor `scripts/prod ship` builds it
([0013](../decisions/0013-falcon-extension-built-panel-in-iframe.md)); production's is
built in the main checkout.

**On a new install**, Falcon's settings start empty: the qBittorrent and SSH logins (a key
path on that machine) and the destinations are entered once on `/falcon`. The extension is
built (`pnpm --dir falcon/extension build`), loaded by hand in Edge from
`falcon/extension/dist/` and pointed at that Stash; after its files change, build again and
press reload on its card.

