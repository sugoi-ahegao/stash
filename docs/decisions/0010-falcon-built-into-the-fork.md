# 0010 — Falcon is built into the fork, not a plugin or a separate program

Date: 2026-11-24 · Status: accepted

## Context

Falcon sends torrents from Edge to qBittorrent on the Pi, watches for finished ones, and
copies the picked ones to this PC and into the library. That needs an HTTP API the browser
extension can call, a poller that always runs, copies that take minutes to hours, stored
settings and state, and a page in the UI.

Options considered:

- **A Stash plugin** (like the loop generator). A plugin can't add HTTP routes of its own,
  and its tasks run in Stash's job queue
  ([0012](0012-falcon-own-copy-runner.md)). Shipping one also means setting up a runtime
  on the Windows side by hand.
- **A separate program** beside Stash. A second thing to install, start, update and secure,
  with its own web server and login, and it would still call Stash to scan.

## Decision

Falcon is part of the fork's server and UI, and every route it has is under `/falcon`.
Its code is kept apart (`internal/falcon/`, `ui/v2.5/src/components/Falcon/`,
`falcon/extension/`), with `// fork` call sites in upstream files
([0002](0002-fork-code-at-call-sites.md)). `internal/falcon` knows Stash only through its
`Stash` interface (scan, library paths, ffmpeg), which `internal/manager/falcon.go` fills.
Only Stash talks to qBittorrent; the extension talks to Stash. Nothing is installed on
the Pi.

## Consequences

- It ships with `stash.exe` and uses Stash's login and API key.
- A change to the server side needs a full ship, which restarts production and pauses
  running copies (they resume from where they stopped).
- Upstream merges can conflict at the call sites and in `go.mod` (`github.com/pkg/sftp`,
  pinned to v1.13.10 because the latest release bumps `golang.org/x/crypto`,
  `golang.org/x/net` and others).
- The API contract is `falcon/README.md`. The extension depends on it: change both
  together.
