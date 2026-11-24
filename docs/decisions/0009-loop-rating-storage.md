# 0009 — Loop rating keeps its own SQLite file, outside Stash's database

Date: 2026-11-24 · Status: accepted

## Context

The loop rating page (`/loops`) shows Pranav two loops, from one scene about 70% of the
time and from two scenes otherwise, and records which he prefers. The picks fit a small
taste model (`pkg/looprating`). Four kinds of data need a home: candidate loops (scene,
time range, clip, and about 30 detector features each), the picks, notes on picks, and
the model's fits.

Options considered:

- **Scene markers** tagged "Featured Loop" (the prototype's plan). A scene would gain up
  to 36 markers, which would show up in its marker list and on the Markers page. The
  features would still need somewhere to go.
- **Custom fields** ([0003](0003-custom-fields-over-schema.md)) can't be queried across
  scenes, and a pick history kept in custom fields would be rewritten on every pick.
- **Fork tables in Stash's database** through `migrations_fork/`
  ([0001](0001-fork-migration-stream.md)). This branch first did that, as migrations 2
  and 3. Pranav doesn't want this experiment in Stash's schema at all.

## Decision

Loop rating has its own SQLite file, **`loops.sqlite`, next to Stash's database** (the
folder of the configured database path). It's opened on first use by
`pkg/looprating/db.go`. Its schema is a set of numbered, embedded steps
(`pkg/looprating/schema/<n>.sql`) tracked by `PRAGMA user_version`. It doesn't use Stash's
migrator or `migrations_fork/`, and the branch adds nothing to Stash's schema.

Tables:

- `loop_candidates`: one row per moment. Holds Stash's scene id, the source file's
  `oshash` / `md5`, status (`picked`, `near_miss`, `rejected`), window and loop times, the
  clip path *relative to the loops folder* (UI config `loopsFolder`), and the detector's
  features as JSON.
- `loop_comparisons`: one row per pick. Holds the pair type (`same_scene` / `cross_scene`),
  each loop's scene id and file fingerprints, the two loop ids, which loop was shown
  first, the answer (`a`, `b`, or the ties `both_good` / `both_bad`; older rows may have
  `cant_tell`), the version id of the question asked, `decision_ms` (time to answer,
  visible time only), flips, the repeat flag, session id, device and time.
- `detector_versions` (schema 3): every change to the detector's code or settings is a
  row (fingerprint, settings, code version, diff against the previous). Every candidate
  carries `detector_version_id`. Stored only; the model doesn't use it yet. The fingerprint covers code and detector settings only. Platform details (subprocess flags, ffmpeg path, decode mode) are left out, so the same detector is one version on Windows and Linux; they go under `detector.runtime` in each result.
- `loop_batches`, `loop_batch_scenes` (with `is_return`), `loop_batch_clips` (schemas 4
  and 5): see "Batches" below.
- `loop_notes`: optional notes on a pick, each aimed at loop A, loop B or the pair.
- `loop_model_fits`: each refit's pick count, leave-one-out accuracy, feature weights and
  per-scene terms (JSON).

Picks and notes are **append-only**: rows are only inserted, never updated or
deduplicated, so taste can be followed over time. Scenes are referenced by scene id plus
oshash/md5. The id is for this library. The fingerprints find the same scene in another
library (prod against dev) or after a rescan. Studio, performers and tags are looked up
through Stash's repository in Go when needed, never copied into the loop tables.

The importer matches each detector result to a scene through the repository. It tries a
fingerprint in the result file, then the source file's oshash if the file is readable,
then the file name. It never uses the scene id written in the result file. Clips are
served in place by `/loop/{id}/clip`.

Rating never calls `sceneAddView` or touches play history
([0004](0004-views-apart-from-plays.md)).

## Consequences

- No migration in Stash's database. The whole experiment is one file: delete it to drop
  the experiment, copy it to back it up or ship it.
- **Stash's own backup doesn't include `loops.sqlite`.** Back it up separately.
- **No SQL joins to Stash's tables.** Analysis by studio, performer or tag goes through
  Go (the repository) or attaches both files in `sqlite3` by hand.
- loops.sqlite steps are forward-only. Add a new numbered file and never edit one that
  has run. A build older than the file's version refuses to open it.
- The model is one Bradley-Terry fit: a loop's utility is its features' score plus its
  scene's term. Same-scene picks cancel the scene terms and teach "which moment".
  Cross-scene picks fit the terms, which rank scenes.

## Batches and retirement

Rating from a pool that only grows invites novelty bias (the newest clips feel best) and
overexposure (the same clips again and again). So pairs come only from the **active
batch**: by default 8 scenes, each with the ~6 clips that were cut for it. A clip
**retires** after it has been shown 4 times (counted from `loop_comparisons`, both sides
of every pair). When fewer than 5 same-scene pairs remain **and a full batch of scenes
is ready** (new scenes nobody has rated, plus returns), the next batch opens, all at once.
It never opens partly full, the first batch included: a version that opened a batch as soon
as one was used up gave each newly generated scene a batch of its own. While a batch fills,
the page says "Next batch: X of 8 scenes ready". Scenes generated meanwhile wait in
a queue and never trickle into a running batch; a long generator run can fill several
waiting batches. Each batch stores its clip pool (`loop_batch_clips`), so clips cut later
don't join a batch that is already open.

A scene may **come back** once N more batches have passed (default 3), with clips he
hasn't seen yet, cut from the windows the generator stored; returning scenes fill at most a
quarter of a batch (`is_return` records which). A scene with no unseen windows doesn't come
back. Each pick records `a_seen_before` / `b_seen_before` (the clips' earlier showings), and
existing picks were backfilled from history. Batch 1 is every scene that had prototype
loops when schema 4 ran.

Settings are UI config values (`loopsBatchSize`, `loopsMaxShows`, `loopsReturnAfter`,
`loopsClipsPerScene`), tuned on `/loops`; changes apply from the next batch. The generator
stores loop points for every candidate window but cuts clip files only for
`loopsClipsPerScene` of them (the picks, then about half near-misses and half rejects), to
avoid roughly 30 MB of unused clips per scene. `loopRecutDue` lists scenes due back whose
clips still need cutting; the generator does that between scenes.

Considered and dropped: letting new scenes trickle into the active batch (re-creates the
novelty bias), and one global pool with per-clip caps alone (still shows the newest
clips first).
