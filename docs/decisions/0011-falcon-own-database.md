# 0011 — Falcon keeps its own SQLite file, outside Stash's database

Date: 2026-11-24 · Status: accepted

## Context

Falcon stores its settings (qBittorrent and SSH logins, destinations), one row per copy,
planned copies, verified file hashes and video check results. Its rows are keyed by
torrent hash, not by anything in Stash.

Options considered:

- **Custom fields or UI config** ([0003](0003-custom-fields-over-schema.md)). A copy
  exists before any scene does, and UI config is no place for passwords or for state
  that's rewritten while a copy runs.
- **Fork tables in Stash's database** through `migrations_fork/`
  ([0001](0001-fork-migration-stream.md)). Migrations are one-way: once production has
  run one, an older build refuses to start on that database.

## Decision

Falcon has **`falcon.sqlite`, next to Stash's database**, as loop rating does
([0009](0009-loop-rating-storage.md)). It's opened by `internal/falcon/store.go`, whose
`schema` list holds the steps, counted in `PRAGMA user_version`. The branch adds nothing
to Stash's schema.

## Consequences

- Delete the file to drop Falcon's state; copy it to back it up.
- **Stash's own backup doesn't include it**, and `scripts/prod pull-data` and
  `scripts/worktree` don't copy it. Each install has its settings entered once.
- The passwords in it are stored as plain text. The API never returns them.
- No SQL joins to Stash's tables.
- Add steps to `schema`; never edit one that has run. A build older than the file's step
  count refuses to open it, so Falcon is off in that build (the rest of Stash runs).
