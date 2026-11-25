# Falcon

Torrents from Edge to qBittorrent on the Pi, then (when Pranav picks them) over SFTP to a
staging folder on this PC, into a final folder, and into Stash with a scan of just that
folder. It runs inside the Stash server; nothing is installed on the Pi.

| part | where |
|---|---|
| server (qBittorrent client, poller, copy runner, REST API) | `internal/falcon/`, wired by `internal/manager/falcon.go` and one `// fork` line in `internal/api/server.go` |
| state (settings, copies) | `falcon.sqlite`, next to Stash's database |
| the `/falcon` page | `ui/v2.5/src/components/Falcon/` |
| Edge extension | `falcon/extension/` |

## REST API: `/falcon/api`

JSON in and out. Auth is Stash's own: the session cookie (the UI) or the `ApiKey` header
(the extension). Errors are a non-2xx status with `{"error": "message"}`.

### `GET /falcon/api/defaults`
What the extension popup needs. `{"startStopped": false}`

### `POST /falcon/api/add`
Add one torrent to qBittorrent, saved under `<savePathBase>/<YYYY-MM-DD>` (today).

```json
{ "magnet": "magnet:?xt=…",            // either this
  "torrent": "<base64 .torrent bytes>", // or this
  "filename": "x.torrent",             // optional, with torrent
  "startStopped": true }               // optional; omitted = the server default
```
→ `200 {"name": "…", "savePath": "/media/pranav/Seagate/torrents/2026-11-24", "startStopped": true,
"hash": "<infohash, lower-case hex; \"\" if unreadable>", "destinations": ["E", "F"]}`

`destinations` are what a copy can be planned to (empty when `hash` is "").

### `GET /falcon/api/torrents`
Every torrent from the last poll (every `pollSeconds`): unfinished first (newest added
first), then finished (newest first). Each has its copy, if one was ever started, and its
planned copy, if any.

```json
{ "polledAt": "2026-11-24T10:00:00Z",   // null before the first poll
  "active": 2, "queued": 1,             // copies running, and waiting in Falcon's queue
  "pollError": "",                      // last poll's error, "" when fine
  "torrents": [
    { "hash": "…", "name": "…", "size": 123, "contentPath": "/media/…/name",
      "savePath": "/media/…/2026-11-24", "addedOn": "…",
      "completedOn": "2026-11-24T09:00:00Z",   // zero time while unfinished
      "state": "stoppedUP",                    // qBittorrent's; "waiting": a plan for a
                                               // torrent qBittorrent doesn't list yet;
                                               // "gone": a copy whose torrent left
      "progress": 0.42, "finished": false,
      "copy": null | Copy,
      "plan": null | {"destination": "E", "note": ""} } ] }
```

A plan with `destination: ""` was cleared by Falcon; `note` says why (its destination
was removed from settings). It shows until it's set again or cleared.
```

`Copy`:
```json
{ "hash": "…", "name": "…", "destination": "E drive",
  "status": "queued" | "copying" | "verifying" | "checking" | "paused" | "failed"
          | "verify_failed" | "check_failed" | "done",
  "bytesDone": 0, "bytesTotal": 0, "error": "",
  "verified": true,            // every file's size and SHA-256 matched the Pi's
  "phaseProgress": 0.4,        // 0..1 of verifying or checking, while it runs
  "active": true,              // running now (copying, verifying or checking)
  "position": 0,               // place in Falcon's queue while queued (1 = next), else 0
  "speed": 12500000,           // bytes a second while copying
  "finalPath": "E:\\…\\name", "updatedAt": "…" }
```

Copies whose torrent is no longer in qBittorrent still show (as torrents with what the
copy knows).

### `POST /falcon/api/poll`
Poll qBittorrent now; returns the same as `GET /torrents`.

### `POST /falcon/api/torrents/{hash}/copy`
`{"destination": "E drive"}` → `Copy`. Queues the copy (or its resume, from each partial
file's size) on Falcon's runner. Body may be empty to resume with the copy's existing
destination.

**The runner.** Copies don't use Stash's job queue (one job at a time, so copies and
scans held each other up). At most `copyParallel` copies run at once, each doing copy →
verify → video check → move; the rest wait in FIFO order. Only the final scan of the
moved path is a Stash scan job. A server restart leaves unfinished copies `paused`.

### `PUT /falcon/api/torrents/{hash}/plan`
`{"destination": "E", "name": "optional, for the page until qBittorrent lists it"}` →
`{"plan": Plan | null, "copy": Copy | null}`. Plans a copy for when the torrent finishes;
if it already has, the copy starts now (`plan` null, `copy` set). The poller starts
planned copies as torrents finish, then drops the plan, so a torrent is copied once.
400 if the destination doesn't exist or the torrent was already copied.

### `DELETE /falcon/api/torrents/{hash}/plan`
Clears a plan. → `204`

### After the copy: verify, then the video check
A finished SFTP copy is **verified** (status `verifying`): each staged file's size, and
its SHA-256 against `sha256sum` run on the Pi. A mismatch → `verify_failed`, `error`
names the file; that staged file is deleted, the rest kept. Resume (`POST …/copy`) is
the Retry: it copies just that file again and verifies again.

Then the **video check** (status `checking`, per `videoCheck`: off / quick / full):
Stash's ffmpeg decodes each staged video (`-f null -`). Decoder errors, an ffmpeg
failure, or a decode ending short of the duration → `check_failed`, left in staging;
`error` says which file and how. Then only:

- `POST /falcon/api/torrents/{hash}/move-anyway` → `Copy` (moved and scanned)
- `POST /falcon/api/torrents/{hash}/discard` → `204`: deletes the staged copy and
  forgets the copy (the torrent shows as not copied). Also allowed for paused/failed.

Pausing during either step pauses the copy; resuming re-runs what wasn't finished (a
resume that copied nothing keeps an earlier verify).

### `GET /falcon/api/torrents/{hash}/report`
What was recorded about a copy's files:
`{"files": [{"file": "Show/ep1.mkv", "size": 1, "sha256": "…"}],
"videos": [{"file": "…", "mode": "full", "status": "ok" | "failed" | "truncated" | "errors",
"errors": 0, "lines": ["first ≤15 ffmpeg error lines"], "decoded": 1.0, "expected": 1.0,
"seconds": 1.0}]}`

### `POST /falcon/api/torrents/{hash}/pause`
Stops the copy, queued or running → `Copy` with status `paused`; its place in the queue
goes to the next one.

### `DELETE /falcon/api/torrents/{hash}/copy`
Forgets a copy that isn't running (the files stay). → `204`

### `GET /falcon/api/settings` / `PUT /falcon/api/settings`
```json
{ "qbitUrl": "http://raspberrypi:8080", "qbitUsername": "admin",
  "qbitPassword": "",          // write-only: GET returns "", PUT "" keeps the stored one
  "qbitPasswordSet": true,     // read-only
  "savePathBase": "/media/pranav/Seagate/torrents",
  "startStopped": false, "pollSeconds": 30,
  "videoCheck": "full",        // "off" | "quick" (keyframes only) | "full"
  "copyParallel": 2,           // copies run at once, 1–6
  "sshHost": "raspberrypi", "sshPort": 22, "sshUser": "pranav",
  "sshPassword": "", "sshPasswordSet": false,   // same write-only rule
  "sshKeyPath": "",            // private key file on this PC; used if set
  "sshHostKey": "",            // read-only: pinned on first connect; PUT "" with
                               // "resetHostKey": true forgets it
  "destinations": [
    { "name": "E drive", "staging": "E:\\sys.tmp\\Falcon\\staging",
      "final": "E:\\sys.tmp\\Falcon\\library",
      "inLibrary": true,       // read-only: final is inside a Stash library path
      "crossVolume": false } ] } // read-only: staging and final are on different drives
```
`final` may contain `<date>`: the day (YYYY-MM-DD, this PC's time) the torrent was added to
qBittorrent (`added_on`). It's filled in when a copy is first aimed at the destination, so
the copy's `finalPath` is the real folder; missing folders are created at the move.
`inLibrary` and `crossVolume` look at the part of `final` above the first `<date>` folder.
`crossVolume` is true only when it can tell (the nearest existing folders are on different
drives); the move is a rename, so it would fail. `<date>` in `staging` is rejected.

### `POST /falcon/api/test`
Tries both connections → `{"qbit": "ok: v5.0.3" | "<error>", "ssh": "ok" | "<error>"}`
