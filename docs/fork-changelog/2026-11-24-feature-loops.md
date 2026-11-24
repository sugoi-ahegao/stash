# Loop rating (/loops) and the loop generator plugin

**Merged:** 2026-11-24 · `feature/loops` into `main-sugoi-ahegao` · 4 commits

## What changed

- **/loops** shows two short loops and asks which makes him want to watch; picks (A, B, both good,
  both bad) and notes feed a small taste model, and the page reports how well it predicts them.
- **Rating batches:** pairs come from a batch of 8 scenes, a clip retires after 4 showings, the next
  batch opens when few pairs remain, and a scene can come back a few batches later. Tuned on /loops.
- **Loop generator plugin:** Start/Stop buttons on /loops and in Settings generate new loops from
  scenes with an O counter of 1 or more, in the background, on the GPU (NudeNet, NVENC).
- Every generated loop records which detector version made it. Picks record how often each clip had
  been shown before.
- `scripts/prod plugins` installs the plugin; `loopRatingImportData` carries dev's picks to prod.


## How it works

Start at the "Loop rating and the loop generator" section of [07 this fork](../codebase/07-this-fork.md)
and [decision 0009](../decisions/0009-loop-rating-storage.md). Everything is in `loops.sqlite` next to
Stash's database (`pkg/looprating/`, schema steps 1-5), clips in the loops folder. The plugin
(`plugins/loop-generator/`) talks to Stash only through GraphQL; it writes a result.json per scene under
`generated/<oshash>/` and calls `loopCandidatesImport`, so new pairs appear at once.


## Tried and changed

- **Scene markers** ("Featured Loop") for the loops: dropped, they'd clutter every scene's marker list.
- **Fork migrations 2-4** in Stash's database for the loop tables: replaced by `loops.sqlite` (0009).
- **10-minute budgets queued in the task queue** for the generator: replaced by Start/Stop with a
  graceful stop flag; Cancel stays a hard kill and the half-done scene is redone.
- **"Can't tell" answer:** removed from the page (old rows keep it).
- **Vertical crops** of portrait scenes: dropped, horizontal videos only.
- **NVDEC decode as the default:** measured about 2x slower than CPU decode here (4K, 5 min: 42 s vs
  20 s), so the CPU decodes by default and NVDEC is the `decode: gpu` option.
- **Cutting a clip for every candidate** (about 30 MB per scene): now loop points are stored for all,
  clips cut only for 6 per scene; more can be cut later from the stored windows.
- **Played scenes first** (play count): replaced by random among scenes with an O counter >= 1.
- Opening the next batch raced when the page asked for stats and a pair at once; a mutex fixed it.


## Watch out

- **Production setup is outside the build:** the Windows venv (README in the plugin), Settings >
  System > Python path (a global setting: other Python plugins use it too), the Loops folder, and
  `scripts/prod plugins`. `scripts/prod ship` does not copy plugins.
- Stash's backup doesn't include `loops.sqlite`; back it up separately.
- A returning scene needs the generator to run, to cut its new clips.
- Batch 1 is every scene that had prototype loops when schema 4 ran on that database.


## Follow-ups

- The loops-on-cards experiment (use the taste model to pick loops for scene cards).


## Docs updated

- `docs/codebase/07-this-fork.md`: new section for loop rating and the generator.
- `docs/codebase/11-production-and-dev.md`: `scripts/prod plugins`.
- `docs/decisions/0009-loop-rating-storage.md`: versions, batches and retirement.
- `.claude/skills/ship-to-prod/SKILL.md`: plugins are installed with `scripts/prod plugins`.
- `plugins/loop-generator/README.md`: Windows setup and options.

## Commits

- feat(ui): loop rating page (/loops) to learn which loops Pranav likes `4e823b0f0`
  > A page that shows two short loops, usually of the same scene and about 30%
  > of the time of two scenes, and asks "Which one makes you want to watch?".
  > Answers are A / B, or the ties "both good" / "both bad". Notes can be left
  > on either clip or on the pair. On desktop both clips play side by side with
  > keyboard answers. On a phone one clip plays at a time and the main button
  > picks the one on screen. Sessions are implicit.
  > 
  > Picks train a small Bradley-Terry model (pkg/looprating) on the loop
  > detector's features, plus a first-shown term and per-scene terms. The page
  > reports how many of his picks the model predicts (leave-one-out). That
  > tells us how to rank loops, and later scenes, for scene cards and the
  > landing page.
  > 
  > Storage is in fork migrations 2-4 (decision 0009): loop candidates keyed by
  > scene and file fingerprint, plus append-only picks, notes and model fits.
  > Clips are served in place from the loops folder setting by /loop/{id}/clip.
  > Rating never counts as a view or a play.
- refactor(api): keep loop rating in its own loops.sqlite, not Stash's DB `d88adfdc9`
  > Pranav doesn't want the loop rating experiment in Stash's schema. Its tables
  > now live in loops.sqlite, next to Stash's database. The file has its own
  > embedded schema steps, versioned with PRAGMA user_version. Fork migrations
  > 2 and 3 are removed, so the branch adds nothing to Stash's database. The
  > whole experiment is one file that is easy to delete, back up or ship.
  > 
  > Scenes are still linked by scene id plus oshash/md5. The importer now matches
  > result files to scenes through Stash's repository instead of SQL joins.
  > 
  > Also in this change:
  > - the page shows its question, "Which one makes you want to watch?", and
  >   each pick stores the question's version id
  > - each pick stores decision_ms, the time from the pair first playing to the
  >   answer, leaving out time with the tab hidden or the note box open
  > 
  > Existing picks, notes, fits and candidates were copied into loops.sqlite
  > (counts verified) before the tables were dropped from the dev database.
- feat(plugin): loop generator task, detector versions, rating batches `b6cb915e8`
  > Plugin plugins/loop-generator: Start/Stop (graceful stop flag), random scenes with an O
  > counter, CPU decode by default, NudeNet and NVENC on the GPU with CPU-fallback warnings,
  > loop points stored for every window but clips cut only for the few rated, recut from
  > stored windows, detector_versions on every candidate. loops.sqlite schemas 3-5: detector
  > versions, scene batches with clip retirement and returning scenes, per-pick exposure.
- feat(api): loopRatingImportData merges another loops.sqlite into this one `6aa7f72d5`
  > Reads a copy of the dev loops.sqlite from a path outside Stash's folder and merges detector
  > versions, candidates, picks, notes, fits and batches, remapping scene ids by oshash/md5
  > and loop ids by (scene, source, window start). Safe to repeat.

## Footprint

```
43 files changed, 6422 insertions(+), 4 deletions(-)
6.9% internal/api/
11.6% pkg/looprating/schema/
23.2% pkg/looprating/
11.6% plugins/loop-generator/
16.2% ui/v2.5/src/components/LoopRating/
13.9% ui/v2.5/src/
```

