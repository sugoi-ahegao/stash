# Falcon: torrents from Edge to the Pi, then into the library

**Merged:** 2026-11-24 · `exp/falcon` into `main-sugoi-ahegao` · 5 commits

## What changed

- An Edge extension sends magnet links and `.torrent` downloads to qBittorrent on the
  Pi, through Stash, into a folder for the day. A toast in the page confirms it and can
  pick where to copy it when it finishes.
- A new `/falcon` page (navbar, hotkey `g f`) lists torrents, copies the picked ones to
  this PC, and shows progress, the queue, pause, resume and each copy's check report.
- Every copy is verified (size and SHA-256 against the Pi's) and video-checked before it
  enters the library, then scanned.
- A destination's final folder may contain `<date>`, the day the torrent was added.
  Settings preview it, and warn about a final folder outside the library or on another
  drive than staging.
- Deleting a torrent in qBittorrent removes it from Falcon.
- Falcon has a logo of Pranav's design, in the extension, the navbar and the page.
- On windows narrower than 1700px the navbar's menu shows icons only (names on hover),
  so Settings, the theme switcher and Help stay on screen.

## How it works

See [07, Falcon](../codebase/07-this-fork.md#falcon-torrents-from-the-browser-to-the-library)
for the map. The API contract is [`falcon/README.md`](../../falcon/README.md) and the
extension's guide is [`falcon/extension/README.md`](../../falcon/extension/README.md).
Server code is in `internal/falcon/`, wired by `internal/manager/falcon.go` and one
`// fork` line in `internal/api/server.go`. State is in `falcon.sqlite`.

## Tried and changed

- **A Stash plugin** was considered and dropped: it can't add HTTP routes
  for the extension, and its tasks run in the job queue
  ([0010](../decisions/0010-falcon-built-into-the-fork.md)).
- **Copies as Stash jobs** were built, then replaced by Falcon's own runner: the job
  manager runs one job at a time, so copies and scans held each other up
  ([0012](../decisions/0012-falcon-own-copy-runner.md)). Two copies at once is the
  default; the Pi tops out around 8 MB/s in total.
- **OS notifications** were replaced by toasts in the page plus a toolbar badge:
  notifications are wanted in the browser only.
- **Logo:** the first one (a spread-winged polygon) read as a blob at 16 px. Five other
  concepts and a redrawn falcon in the style of Pranav's design were dropped for a trace
  of the design itself (a navy-and-white mock-up, white bird thresholded and fitted with
  curves; the eye redrawn by hand). A simpler cut for 16 px and the navbar (rounder head,
  no eye) was tried and dropped because the head looked wrong: the real trace is used at
  every size, though its head is hard to make out at 16 px.
- **Navbar overflow:** the labelled bar was already too wide below about 1410px, and
  Falcon's entry moved that to about 1510px (more on list pages with a New button).
  Making only Falcon an icon wouldn't have freed enough, so the whole menu drops its
  labels below 1700px.
- **`<date>`** in final folders was added to match the Pi's dated folders (all 280 dated
  folders there matched `added_on` in this PC's time zone when it was built). It's filled
  in when a copy is first aimed at a destination, so editing a destination later doesn't
  move existing copies.

## Watch out

- **Full ship** (server code and a new Go dependency, `github.com/pkg/sftp` pinned to
  v1.13.10; `@latest` also bumps `golang.org/x/crypto`, `golang.org/x/net` and others).
- No change to Stash's schema. `falcon.sqlite` is created beside the database, isn't in
  Stash's backup, and holds the qBittorrent and SSH passwords as plain text
  ([0011](../decisions/0011-falcon-own-database.md)).
- **Production starts with empty settings:** enter the logins, the Windows path of the SSH
  key and the destinations once on `/falcon`. Staging and final must be on the same drive.
- Load the extension in Edge (or press reload on its card after an update) and set the
  Stash URL and API key in its popup.
- Not tried when this was written: the extension in real Edge as a whole (including the
  toast buttons and catching `.torrent` downloads), the quick video check against the Pi,
  the drive check and the move on real Windows. The verify-failed and check-failed page
  states were seen only with made-up rows.
- Extension limits: magnets opened by script aren't caught, a fetched `.torrent` is lost
  if Stash is unreachable, and POST-only torrent links fail.

## Follow-ups

- Run `node --test falcon/extension/test/` from `scripts/check`.

## Docs updated

- `docs/codebase/07-this-fork.md`: Falcon's section, the file map and conflict list, and
  the navbar's icon-only width.
- `docs/codebase/README.md`, `docs/codebase/01-orientation.md`: Falcon's REST API and
  database are exceptions to "GraphQL only, one SQLite file".
- `docs/codebase/11-production-and-dev.md`: `falcon.sqlite` in production's files.
- `docs/decisions/0010` to `0012`, and their index.
- `falcon/README.md` (API contract), `falcon/extension/README.md`.
- `CLAUDE.md`: Falcon added to the summary of how the UI talks to the server, and a
  "Read before you change things" row for Falcon and its extension.
- `.claude/skills/`: none needed; no procedure changes.

## Commits

- feat(falcon): copy finished torrents from the Pi into the library `a47f8d246`
- feat(falcon): the /falcon page, its settings and navbar entry `3f1221e75`
- fix(ui): navbar menu shows icons only below 1700px `2277cd175`
- feat(falcon): Edge extension that sends magnets and torrents through stash `e8d0fd5b3`
- docs: Falcon's section and decisions 0010 to 0012 `6cc633d53`
