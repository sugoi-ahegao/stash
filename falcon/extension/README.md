# Falcon for Edge

Sends magnet links and `.torrent` downloads to qBittorrent on the Pi, through Stash's
Falcon API (`POST /falcon/api/add`; see [`../README.md`](../README.md)). It only talks
to Stash, never to qBittorrent.

## Load it

1. `edge://extensions` → turn on **Developer mode**.
2. **Load unpacked** → pick this folder (`falcon/extension`).
3. On Falcon's **Details** page, turn on **Allow access to file URLs** (see below).
4. Pin it, open the popup → **Settings**: set the Stash URL and API key → **Test** → **Save**.

After editing a file, press the reload button on the extension's card. Pages that were
already open keep the old content script until they're reloaded; a magnet click there
goes to the OS as before.

## What it does

- **Magnet links**: a click or middle-click on any `magnet:` link, on any page or frame
  (shadow DOM too), goes to Stash instead of the OS.
- **`.torrent` downloads**: recognised by mime `application/x-bittorrent` or a URL or
  filename ending in `.torrent`. The download is cancelled and erased from the download
  list, the URL is fetched again with the site's cookies, and the bytes go to Stash.
  If that fetch fails or returns something that isn't a torrent (a login page), or the
  download is a `blob:`/`data:` URL, the download is left to finish instead; the file
  is then read from disk, sent, and deleted (it's kept if Stash says no).
- **Only downloads that start while it runs.** A `.torrent` download that began before
  the browser or the extension last started is never sent: not when Edge resumes it
  after a restart, restores it with a session, re-reports it from its download history,
  or when it was running while the extension was reloaded (`startedThisSession` in
  `lib.js`; the session start lives in session storage, which Edge clears on both).
  Such a download just finishes as a normal file. This guards against a pile of old
  torrents being re-added to the Pi at once, which happened on 2026-11-24 (105 in five
  seconds; the trigger in Edge wasn't pinned down).
- A toast in the page after each send, bottom right: **Added to Pi: name** with the
  save path (gone after 5 s), or **Falcon: not added** with the error (20 s, or click
  it away). No Windows notifications. The toolbar badge also shows a green ✓ or a
  red ! for a few seconds, which is all you get on pages that can't show a toast
  (edge:// pages, the PDF viewer).
- When Falcon's settings have destinations, the **Added to Pi** toast also offers them:
  **No copy** or a destination such as **E**. A pick plans the copy, and Stash starts it
  by itself when the torrent finishes (at once if it already has). With no default
  destination, **No copy** is chosen at first and the toast stays until you close it
  (×). With one, the default is already chosen (and planned), so the toast goes after
  15 s unless you click a destination.

## Popup

- **Start stopped**: shows the server default (`GET /falcon/api/defaults`). Ticking or
  unticking it sets an override that's sent with every add until **Use server default**
  clears it. With no override, the server decides.
- **Settings**: Stash URL (default `http://localhost:9999`) and API key (Stash →
  Settings → Security; leave empty if Stash has no login). **Test** tries the values in
  the boxes without saving them.

## Allow access to file URLs

Edge turns this off for every unpacked extension. Without it Falcon can't read a
download from disk, so the fallback above fails and the toast says so (the
`.torrent` stays in your Downloads folder). Normal `.torrent` links don't need it.

## Known limits

- A torrent served only in answer to a POST form isn't fetched again correctly; the
  fallback download then saves whatever the GET returns.
- The re-fetch sends the site's cookies but not the page's `Referer`; a site that
  checks it fails the fetch and gets the fallback.
- If Stash is unreachable after a successful fetch, the torrent isn't kept: download it
  again once Stash is up.
- `magnet:` links opened by script (`location = "magnet:…"`) rather than a link click
  aren't caught.

## Files

| file | what |
|---|---|
| `manifest.json` | MV3 manifest |
| `background.js` | service worker: download detection, the two routes, toasts and the badge |
| `content.js` | magnet click catcher (classic script, all frames), and the toasts (top frame, shadow DOM) |
| `popup.html` / `.css` / `.js` | the popup |
| `stash.js` | settings and the two calls to Stash |
| `lib.js` | pure logic, tested: magnet names, torrent detection, base64, requests |
| `icons/falcon.svg` | the logo; `icons/make-icons.py` redraws the PNGs and the Stash UI's icon from it (Pillow) |

Tests: `node --test falcon/extension/test/` from the repo root (Node 22).
