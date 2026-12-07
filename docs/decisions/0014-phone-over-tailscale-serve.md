# 0014 — A phone reaches dev servers through Tailscale Serve on Windows, with WSL left in NAT mode

Date: 2026-12-04 · Status: accepted

## Context

Phone work meant running `scripts/phone` per worktree: a Windows admin prompt, a portproxy
entry to WSL's address (which changes on restart) and a firewall rule, giving plain HTTP on
the home Wi-Fi only. The goal: start any worktree's server and open it on the iPhone at
once, over HTTPS, with no per-worktree step. Tailscale ran inside WSL as `zeus-wsl`.

## Decision

Tailscale runs on Windows only, as `zeus`. Tailscale Serve there holds a permanent HTTPS
entry for each port in 3980–3998 and 9980–9998, plus production's 9999 (added 2026-12-07), forwarding to `http://localhost:<same port>`,
which WSL's localhost forwarding delivers. `scripts/worktree` allocates only inside that
range. The repo doesn't call Tailscale; its only part is Vite's `server.allowedHosts`.

## Alternatives

- **WSL mirrored networking.** The first plan. With Serve it adds nothing for the phone
  (NAT's localhost forwarding already reaches WSL from Windows). It would only let WSL reach
  Windows Ollama at `localhost`, and costs a port space shared with Windows (where Serve's
  entries could stop WSL binding the same ports; not tested), a `wsl --shutdown`, and
  reported Docker Desktop quirks.
- **The dev servers serve HTTPS with `tailscale cert` files.** No forwarding layer, but
  stash and Vite then answer HTTPS only, on a name `localhost` doesn't match, so scripts,
  health checks, browser agents and the PC browser all have to change; reaching WSL on
  the PC's own tailnet address needs mirrored mode and more settings; the phone needs a
  Hyper-V firewall rule; and the 90-day certificate has to be re-fetched, with restarts.
- **`scripts/dev` adds Serve entries as it starts.** No fixed range, but the repo would
  drive Windows Tailscale, branches without the script would get nothing, and entries
  would pile up. A fixed range is set once.
- **Vite proxies the backend, one port per checkout.** A list of backend paths to keep in
  step with the router (several resemble UI routes), and still a proxy.
- **LAN portproxy** (`scripts/phone`, removed). Per worktree, an admin prompt, HTTP, home only.

## Consequences

- It is a proxy layer, but one with nothing to run, and certificates look after themselves.
- 19 port pairs. `scripts/worktree` fails when they're used up; widening means more Serve
  entries and a lower `LOWEST_SERVER_PORT`.
- Branches need the `allowedHosts` line, or the phone gets a 403.
- Dev has no login, so the tailnet is its only protection, for anything on those ports.
- Remote SSH into WSL (Tailscale SSH on `zeus-wsl`) was given up rather than replaced
  with an OpenSSH server in WSL.
- Never `tailscale serve reset`: other, unrelated entries live on the same PC.

## Machine footprint

Everything changed outside the repo. Commands and undo steps:
[11, Machine setup](../codebase/11-production-and-dev.md#machine-setup-and-how-to-undo-it).

| Where | Change | Undo |
|---|---|---|
| Windows Tailscale | signed in as `zeus`, "Run unattended" on | log out; turn it off |
| Tailscale admin console | key expiry off for `zeus`; `zeus-wsl` removed | re-enable; re-add by installing in WSL |
| Windows Tailscale Serve | 39 HTTPS entries, 3980–3998, 9980–9998 and 9999 (production) | `serve --https=<port> off` for each |
| WSL | Tailscale logged out and purged, `/var/lib/tailscale` deleted (Tailscale SSH goes with it); its apt source and keyring remain | reinstall, `sudo tailscale up --ssh --hostname=zeus-wsl` |
| Windows netsh and firewall | `scripts/phone`'s portproxy `:3998`, `:9998` and rule `stash phone 3998-9998` removed | the script, from git history |
| Certificates | issued and renewed by Tailscale Serve; no files of ours | none needed |
| Unchanged | `.wslconfig`, Hyper-V firewall, `~/.zshrc` `OLLAMA_HOST`, Wi-Fi still Private | |
