# Open any worktree on a phone over HTTPS, through Tailscale Serve

**Merged:** 2026-12-04 · `chore/tailscale-https` into `main-sugoi-ahegao` · 2 commits

## What changed

- A running worktree's dev UI opens on the iPhone, with Tailscale on, at
  `https://zeus.tail0b8bc8.ts.net:<UI port>`: from anywhere, with a real certificate, and
  with nothing to run per worktree.
- `scripts/phone` is gone.
- New worktrees get ports no lower than 9980/3980 (19 pairs).

## How it works

Tailscale on Windows (machine `zeus`) holds a permanent Serve entry for every port in
3980–3998 and 9980–9998, each forwarding to the same port on `localhost`; WSL's NAT-mode
localhost forwarding delivers it. The repo's part is Vite's `server.allowedHosts`
(`ui/v2.5/vite.config.js`) and `LOWEST_SERVER_PORT` in `scripts/worktree`. Setup,
certificates and the commands for the entries:
[11, On a phone](../codebase/11-production-and-dev.md#on-a-phone). Why:
[0014](../decisions/0014-phone-over-tailscale-serve.md).

### Machine footprint

Changed outside the repo on 2026-12-04, with undo steps in
[11, Machine setup](../codebase/11-production-and-dev.md#machine-setup-and-how-to-undo-it):
Windows Tailscale signed in as `zeus`, "Run unattended" on, key expiry off; 38 Serve
entries; Tailscale logged out and purged from WSL and `zeus-wsl` removed; `scripts/phone`'s
portproxy and firewall rule removed. `.wslconfig`, the Hyper-V firewall and `OLLAMA_HOST`
are unchanged.

## Tried and changed

- **WSL mirrored networking** was the starting plan (the branch began as
  `chore/wsl-mirrored`). Dropped before any machine change: with Serve it adds nothing for
  the phone.
- **Dev servers serving HTTPS themselves** with `tailscale cert` files: dropped, since
  `localhost` would stop answering plain HTTP and the certificate would need re-fetching
  and restarts.
- **`scripts/dev` adding Serve entries** as it starts: planned first, replaced by the fixed
  range, which also covers branches without the script change and keeps the repo from
  driving Tailscale.
- **Vite proxying the backend** to need one port per checkout: dropped, a list of backend
  paths to maintain, and still a proxy.
- **LAN portproxy** (`scripts/phone`): replaced.
- **SSH into WSL**: Tailscale SSH on the WSL node had been used from the Mac. An OpenSSH
  server in WSL behind a Serve TCP entry was offered; Pranav chose to drop remote SSH.
- A one-port trial (3992 and 9992) came before the full range, because Windows reaches
  those servers on `::1` only. Serve handles that; GraphQL, its websocket and Vite's
  hot reload worked, and the phone check passed.

## Watch out

- A branch without the `allowedHosts` line answers **403** on the phone until main is
  merged or rebased into it and its UI restarted.
- Never `tailscale serve reset` on this PC: unrelated entries (`:443`, `:8443`) live there.
- Dev has no login; everything on `localhost` in the two ranges is open to the tailnet.
- The new port floor wasn't tried by creating a worktree.
- No migrations, and nothing production needs.

## Follow-ups

- Optional: remove the leftover Tailscale apt source and keyring in WSL (needs sudo).
- `local-llm` wasn't checked: Ollama on Windows wasn't running that day.

## Docs updated

- `CLAUDE.md`: dropped `scripts/phone` from the commands, added the phone address.
- `docs/codebase/11-production-and-dev.md`: "On a phone" rewritten, with certificates, the
  Serve commands and every machine change with its undo.
- `docs/decisions/0014-phone-over-tailscale-serve.md`: new, with the alternatives and the
  machine footprint; indexed in `docs/decisions/README.md`.

## Commits

- feat(tooling): open any worktree on a phone over HTTPS through Tailscale Serve `80fa5fa07`
  > Windows Tailscale Serve holds fixed HTTPS entries for ports 3980-3998 and
  > 9980-9998, so nothing runs per worktree: Vite allows .ts.net hosts, worktree
  > ports stop at 9980/3980, and scripts/phone (LAN portproxy, admin prompt,
  > plain HTTP) is removed.
- docs: phone access over Tailscale, its machine footprint and undo `9a02a9147`

## Footprint

```
7 files changed, 150 insertions(+), 195 deletions(-)
14.2% docs/codebase/
28.5% docs/decisions/
28.5% scripts/
14.2% ui/v2.5/
```
