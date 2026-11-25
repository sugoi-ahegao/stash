# 0012 — Falcon copies run on its own runner, not Stash's job queue

Date: 2026-11-24 · Status: accepted

## Context

A Falcon copy pulls gigabytes from the Pi, then hashes and decodes them: minutes to hours.
The first version ran each copy as a Stash job. Stash's job manager runs **one job at a
time**, so a copy waited behind scans and generates, and held them up in turn.

## Decision

Falcon has its own runner (`internal/falcon/runner.go`): a FIFO queue, at most
`copyParallel` copies at once (default 2, 1–6), each doing copy → verify → video check →
move. Only the final scan of the moved path is a Stash job. Progress, pause and resume
are on `/falcon`.

## Consequences

- Copies don't show in Stash's task list and can't be stopped from it.
- The video check's ffmpeg runs beside whatever Stash jobs are running.
- The queue lives in memory. A restart leaves unfinished copies `paused`; resuming
  continues each file from its staged size.
- Two parallel copies together reach about 8 MB/s, the Pi's limit: running two keeps one
  from blocking the other, and doesn't finish them sooner.
