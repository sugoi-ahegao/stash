# Falcon

Torrents from Edge to qBittorrent on the Pi, then (when Pranav picks them) over SFTP to a
staging folder on this PC, into a final folder, and into Stash with a scan of just that
folder. It runs inside the Stash server; nothing is installed on the Pi.

| part | where |
|---|---|
| server (qBittorrent client, poller, copy runner, REST API) | `internal/falcon/`, wired by `internal/manager/falcon.go` and one `// fork` line in `internal/api/server.go` |
| state (settings, copies) | `falcon.sqlite`, next to Stash's database |
| the `/falcon` page | `ui/v2.5/src/components/Falcon/` |
| Edge extension, with the "do I already have this?" search and its test bench | `falcon/extension/` |

## REST API: `/falcon/api`

JSON in and out. Auth is Stash's own: the session cookie (the UI) or the `ApiKey` header
(the extension). Errors are a non-2xx status with `{"error": "message"}`.

### `GET /falcon/api/defaults`
What the extension's panel needs. `{"startStopped": false}`

### `POST /falcon/api/add`
Add one torrent to qBittorrent, saved under `<savePathBase>/<YYYY-MM-DD>` (today).

```json
{ "magnet": "magnet:?xt=…",            // either this
  "torrent": "<base64 .torrent bytes>", // or this
  "filename": "x.torrent",             // optional, with torrent
  "startStopped": true }               // optional; omitted = the server default
```
→ `200 {"name": "…", "savePath": "/media/pranav/Seagate/torrents/2026-11-24", "startStopped": true,
"hash": "<infohash, lower-case hex; \"\" if unreadable>", "destinations": ["E", "F"], "planned": "E",
"alreadyThere": false}`

If qBittorrent already lists the infohash, nothing is added or planned: `alreadyThere`
is true, `name`, `savePath` and `hash` are that torrent's, and `destinations` is empty.

`destinations` are what a copy can be planned to (empty when `hash` is ""). `planned` is
the default destination the torrent was planned to on the spot, or "" (no default set,
no hash, or it already had a plan or a copy).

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
      "plan": null | {"destination": "E", "note": "", "source": "picked"} } ] }
```

A plan with `destination: ""` was cleared by Falcon; `note` says why (its destination
was removed from settings). It shows until it's set again or cleared.

`source` is `picked` (by hand), `default` (the default destination) or `none` ("No copy"
picked while a default is set; `destination` is "" and it stops the default coming back).
With `defaultDestination` set, each poll plans it for every listed torrent that hasn't
finished and has no plan or copy, including ones already downloading when it was set.
Torrents that had finished are never planned by it, so setting a default doesn't copy
the backlog. `default` plans follow the setting: re-pointed when it changes (a rename),
dropped when it's unset or its destination deleted. A pick replaces one.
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
moved path is a Stash scan job. It generates covers, phashes, previews and sprites as
Falcon's `generate` setting says (all on unless changed), for just the imported files.
Everything else (image thumbnails and phashes, clip previews, rescan) comes from the scan
options saved on Stash's Tasks page (UI config `taskDefaults.scan`, else
`defaults.scan_task`). The four aren't taken from there on purpose: Stash's scanner
re-runs an unchanged file's handlers when an enabled output is missing, so previews on
there would generate previews for the whole library. A server restart leaves unfinished
copies `paused`.

With `identify` on, an **Identify** job ("Falcon: identifying …" in the job queue) is
queued right after the scan. Stash runs one job at a time, so it starts when the scan
is done; it then finds the scenes under the copy's final path (a folder, or the single
file) and identifies only those, by scene ID. No scenes found means nothing runs (an
Identify with no scope would cover the whole library). Its options are the Identify
dialog's saved defaults (`defaults.identify_task`); with none saved, every configured
stash-box is a source, with the dialog's default options (title overwritten; studio,
performers and tags merged and created; cover set; not organized; multiple matches and
single-name performers skipped). No defaults and no stash-box: skipped, with a log
line. To save defaults without identifying anything: Tasks › Identify, pick sources
and options, **Set as default**, then close the dialog.

### `PUT /falcon/api/torrents/{hash}/plan`
`{"destination": "E", "name": "optional, for the page until qBittorrent lists it"}` →
`{"plan": Plan | null, "copy": Copy | null}`. Plans a copy for when the torrent finishes;
if it already has, the copy starts now (`plan` null, `copy` set). The poller starts
planned copies as torrents finish, then drops the plan, so a torrent is copied once.
400 if the destination doesn't exist or the torrent was already copied.

### `DELETE /falcon/api/torrents/{hash}/plan`
Clears a plan ("No copy"). With a default destination set it leaves a `none` plan instead,
so the default isn't planned again. → `204`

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

The copy's `videoCheck` says how the check went: `"3 videos ok"`, `"1 of 3 videos ok"`,
`"skipped: no videos"` or `"off"` (`""` before it ran). The page shows it on a done copy.

### What a torrent can hold
The whole torrent is copied, whatever is in it: a single file, or a folder with any
number of videos in nested folders, pictures, `.nfo`s, subtitles, empty files. Every
file is verified; every video (by extension, `videoExts` in `videocheck.go`) is checked;
the tree moves into the final folder as it was. A torrent with no video (a picture set)
copies, verifies and moves, and its video check is `skipped: no videos`. Stash's scan
then imports what its libraries take: videos as scenes, pictures as images (neither
library excludes images). Loose pictures don't become a gallery unless Stash's "create
galleries from folders" is on or the folder has a `.forcegallery` file; a zip becomes a
gallery either way.

### The copy speed limit
`copySpeedLimit` caps what all running copies take from the Pi together (one shared
token bucket, `throttle.go`), so `copyParallel` copies share it rather than each getting
it. It limits the SFTP transfer only: the verify's `sha256sum` still reads each file on
the Pi once, at disk speed. `copyParallel: 1` helps the Pi too: one transfer means one
SSH session and one file read at a time, so its disk seeks less, and the verify of one
copy doesn't overlap another's transfer.

### Library search: `POST /falcon/api/match`
"Do I already have this?", the extension's search panel. `{"query": "<a release-style name, any layout>", "exclude": [sceneId]}`
(`exclude` is for the hit-rate test) →

```json
{ "verdict": "very_likely" | "maybe" | "none",   // the best match's
  "understood": {"studios": [], "performers": [], "dates": ["2024-03-15"], "words": []},
  "matches": [                                    // best first, at most 25
    { "sceneId": 1, "title": "", "date": "", "studio": "", "performers": [],
      "file": "", "size": 0, "height": 1080, "score": 85, "percent": 82,
      "hits": {"studio": "good" | "partial" | "", "performers": [], "words": []},
      "verdict": "very_likely" | "maybe" | "weak",
      "chips": [ {"kind": "studio" | "performer" | "date" | "title" | "file" | "code",
                  "tone": "good" | "partial" | "miss", "text": "same date"} ] } ] }
```

`percent` is `score` on a 0–100 scale (40: "maybe" starts; 75: "very likely"; not a
probability). `hits` is what the input named, for the cards' match row: performers by name,
`words` the folded words of the title (the file name without one). `height` is the
file's shorter side, so a vertical 1080×1920 is 1080.

400 for an empty query or one over 2000 characters. The ranking is
`internal/falcon/match/`; each search reads a fresh snapshot of Stash's library
(`internal/manager/falcon_match.go`).

### `GET /falcon/api/match/tuning` / `PUT /falcon/api/match/tuning`
The ranking's weights: `{"knobs": [{"key", "label", "min", "max", "step", "default",
"value"}]}`. PUT `{"values": {"<key>": n}}` replaces the tuned ones (`{}`: defaults) and
returns the same. Stored in falcon.sqlite (`match_tuning`), apart from the defaults in
`internal/falcon/match/tuning.go`.

### The test bench: `/falcon/api/match/bench`, `/falcon/api/match/cases`
Cases are a search and the scene it should find (0: it isn't in the library), kept in
falcon.sqlite (`match_cases`): `mine`, saved from real searches, and `generated`.

- `POST /match/bench` `{"generated": bool}` runs yours (and, if asked, the generated ones)
  with the tuned weights → `{"generatedTotal": 0, "cases": [{"id", "query", "source",
  "shape", "sceneId", "expected", "mark": "pass" | "close" | "miss", "rank", "verdict",
  "top"}]}`. pass: ranked 1st (a missing scene: nothing "very likely"); close: 2nd or 3rd.
- `POST /match/cases` `{"query", "sceneId"}` saves one of yours (the same query replaces)
  → 204. `DELETE /match/cases/{id}` → 204.
- `POST /match/cases/generate` replaces the generated cases (100 scenes, fixed seed,
  `internal/falcon/match/generate.go`) → 204.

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
  "copySpeedLimit": 0,         // MB/s (1024-based) for all copies together; 0 = unlimited
  "sshHost": "raspberrypi", "sshPort": 22, "sshUser": "pranav",
  "sshPassword": "", "sshPasswordSet": false,   // same write-only rule
  "sshKeyPath": "",            // private key file on this PC; used if set
  "sshHostKey": "",            // read-only: pinned on first connect; PUT "" with
                               // "resetHostKey": true forgets it
  "destinations": [
    { "name": "E drive", "staging": "E:\\sys.tmp\\Falcon\\staging",
      "final": "E:\\sys.tmp\\Falcon\\library",
      "inLibrary": true,       // read-only: final is inside a Stash library path
      "crossVolume": false } ],  // read-only: staging and final are on different drives
  "defaultDestination": "E drive", // planned for every torrent unless one is picked; ""
                               // for none. A name no destination has is saved as ""
  "generate": {"covers": true, "phashes": true, "previews": true, "sprites": true},
                               // what the scan makes for imported videos; all true until
                               // saved; a PUT without it keeps the stored one
  "identify": true }           // Identify the import's new scenes after the scan; true
                               // until saved; a PUT without it keeps the stored one
```
`final` may contain `<date>`: the day (YYYY-MM-DD, this PC's time) the torrent was added to
qBittorrent (`added_on`). It's filled in when a copy is first aimed at the destination, so
the copy's `finalPath` is the real folder; missing folders are created at the move.
`inLibrary` and `crossVolume` look at the part of `final` above the first `<date>` folder.
`crossVolume` is true only when it can tell (the nearest existing folders are on different
drives); the move is a rename, so it would fail. `<date>` in `staging` is rejected.

### `POST /falcon/api/test`
Tries both connections → `{"qbit": "ok: v5.0.3" | "<error>", "ssh": "ok" | "<error>"}`
