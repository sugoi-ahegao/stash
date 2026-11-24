# Loop batches open only when full

**Merged:** 2026-11-24 · `feature/loops` into `main-sugoi-ahegao` · follow-up

## What changed

- A rating batch opens only when a full batch of scenes is ready (new scenes plus returns), the
  first one included. Before, an exhausted batch opened with whatever was waiting, so each newly
  generated scene became its own batch on prod.
- When nothing is left to rate, /loops says "Next batch: X of 8 scenes ready" with Start/Stop.
- The generator status line is centred and says whether NudeNet ran on the GPU or CPU.
- The detector fingerprint ignores platform details (Windows' `NO_WINDOW` flag gave Windows and
  Linux different versions of the same detector). They are recorded under `detector.runtime`.

## How it works

`PlanBatches` in `pkg/looprating/batches.go`; `scenes_ready` and `batch_size` on `LoopBatchInfo`.
Existing batches are left alone: no data was changed.

## Tried and changed

Nothing notable.

## Watch out

Detector versions created from now on use a fingerprint without `NO_WINDOW`, so each platform
registers one new version once. Existing versions keep their numbers. Single-scene batches already
opened on prod stay as they are. Don't ship while the generator is running (press Stop first).

## Follow-ups

None.

## Docs updated

- `docs/decisions/0009-loop-rating-storage.md`: batches open only when full; the fingerprint's scope.

## Commits

- fix(loops): batches open only when full, centred generator status, platform-free fingerprint
