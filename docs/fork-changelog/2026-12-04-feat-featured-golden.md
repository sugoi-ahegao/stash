# Golden and featured icons light up on the scene page

**Merged:** 2026-12-04 · `feat/featured-golden` into `main-sugoi-ahegao` · 1 commits

## What changed

- On the scene page, a golden scene's fire icon and a featured scene's crown icon now turn orange/gold and glow. Before, the icon stayed white and the glow went around the button's square.

## How it works

The `golden` / `featured` color and drop-shadow moved from the button to its `.fa-icon` (`.golden-button` in `ui/v2.5/src/components/Scenes/golden-card.scss`, `.featured-button` in `ui/v2.5/src/components/Scenes/styles.scss`). The pb theme's `html[data-theme="pb"] .btn-secondary` sets the button's color and out-ranks the old rule; a color on the icon itself wins regardless.

## Tried and changed

Nothing notable.

## Watch out

Nothing.

## Follow-ups

None.

## Docs updated

None needed: no doc describes these buttons' styling.

## Commits

- fix(ui): light up the golden and featured icons, not their buttons' squares `7fd9ff1cb`

## Footprint

```
2 files changed, 5 insertions(+), 2 deletions(-)
100.0% ui/v2.5/src/components/Scenes/
```
