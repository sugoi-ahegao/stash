# Falcon for Edge

Sends magnet links and `.torrent` downloads to qBittorrent on the Pi, through Stash's
Falcon API (`POST /falcon/api/add`; see [`../README.md`](../README.md)), and checks
whether the library already has a name. It only talks to Stash, never to qBittorrent.

## Load it

The search panel and the bench page are React, Tailwind and shadcn/ui, built by Vite into
`dist/` (gitignored). **Edge loads `dist/`, not this folder.**

1. In WSL, from the repo root (Node 22, pnpm):

   ```bash
   pnpm --dir falcon/extension install   # once, and after package.json changes
   pnpm --dir falcon/extension build     # build:dev for the dev build; watch to rebuild on save
   ```

2. `edge://extensions` → turn on **Developer mode**.
3. **Load unpacked** → pick `falcon/extension/dist` (from Windows,
   `\\wsl.localhost\Ubuntu\…\falcon\extension\dist`).
4. On Falcon's **Details** page, turn on **Allow access to file URLs** (see below).
5. Pin it, click the toolbar icon to show the panel, open its gear: set the Stash URL and
   API key → **Test** → **Save**. The shortcut is set (or changed) at
   `edge://extensions/shortcuts`.

After a change, build again and press the reload button on the extension's card. Pages
that were already open keep the old content script until they're reloaded; a magnet click
there goes to the OS as before. Edge identifies an unpacked extension by its folder, so
loading it from another folder is a new extension with empty settings.

The **dev build** (`build:dev`) differs in one thing: the panel's settings have a
**Toasts** section (made-up toasts to look at). A normal build doesn't show it.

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
- A toast in the page after each send: the torrent's name over **Added to Pi**, or
  **Already on the Pi** (grey, not an error: the server checks the infohash first, and
  nothing is added or planned), or a red **Falcon: not added** with the error (20 s, or
  click it away). A click on either of the first two opens the torrent on Stash's
  `/falcon?hash=…` page in a new tab; they go by themselves after 15 s, though not while
  the pointer is on them. No Windows notifications. The toolbar badge also shows a green ✓
  or a red ! for a few seconds, which is all you get on pages that can't show a toast
  (edge:// pages, the PDF viewer).
- A purple **DEV** badge on the toolbar icon whenever the Stash URL isn't production's
  (`http://localhost:9999`), so a dev copy loaded beside the real one is easy to tell apart.
- When Falcon's settings have destinations, the **Added to Pi** toast states the plan,
  **→ E** (the default destination, already planned) or **→ no copy**, with **change**
  beside it. Changing takes that click and then a pick (**No copy** or a destination);
  nothing else touches the plan. The toast stays while the choices are open. Stash starts
  a planned copy by itself when the torrent finishes (at once if it already has).

## The search panel

A round launcher in the page, bottom right, and a panel that opens above it. The toolbar
icon turns Falcon on (panel open) and off for the tab; the launcher stays, and only opens
and closes the panel. **Alt+Shift+F** opens it with the caret in the search box (turning
Falcon on if need be) and closes it, as does **Esc** in an empty box. **×** in the
panel's bar turns Falcon off. All of that, and the last search, belongs to the tab you
opened it in: it follows that tab from page to page (`background.js` keeps it in session
storage under the tab's id), other tabs don't get it, and a result opened in a new tab
comes without it. Drag the launcher or the bar and it docks to the nearer side, no higher
than leaves room for the panel above; the place is the same for every tab.

**Toasts** stack above the panel's top edge, or above the launcher when closed, moving
with it; newest at the bottom, three at most; the panel gives up height so none leaves
the screen. With Falcon off in the tab, they're the page's bottom right corner.

`panel.js` lays out toasts, panel and launcher as one column; `content.js` draws the
toasts into the slot `panel.js` names.

It is `panel.html`, the extension's own page, in a frame that `panel.js` puts in the site's
(inside a closed shadow root): the site can't read the results or the API key in
thumbnail addresses, style it, or see what's typed. Nothing is added to a page while the
panel is off. It can't appear on edge:// pages, the new tab page, the PDF viewer or the
extension store (the badge shows a red !), nor over a fullscreen video.

- **Search**: paste or type a release-style name in any layout; it searches as you type
  (`POST /falcon/api/match`) and shows the scenes it might be as cards, best first, styled
  after Stash's Scenes page (toolbar and cards), one to a row with the thumbnail on the
  left. Under the title: studio and date, then the performers on one line (two names,
  the typed ones first, and +N for the rest). A card opens the
  scene in Stash in a new tab; hovering names the file and says why it matched. The tab's
  last search comes back on its next page.
- **The match row** on every card, always **studio · performer · date · resolution**
  (`pips` in `src/view.js`): green, it matches what was typed (for resolution, yours is
  the same or higher); red, it differs (or the typed resolution is higher); grey, none
  was typed or the library doesn't say. A sister studio is amber (related). The number
  beside it is the score. The resolution pip names yours; the ranking ignores resolution.
- **Start downloads right away** (settings): on, new torrents start; off, they're added
  paused. Until you switch it, it follows Falcon's server setting
  (`GET /falcon/api/defaults`); once switched it's an override sent with every add, until
  **Use Falcon's server setting** clears it.
- **Stash URL** (default `http://localhost:9999`) and **API key** (Stash → Settings →
  Security; leave empty if Stash has no login). **Test** tries the values in the boxes
  without saving them.

## Tuning and test bench

A full tab, opened from the panel's settings: the ranking's weights as sliders, the same
search with everything Stash says about each result (verdict, why it matched, score), and
the saved cases with how each ranks now (pass: 1st; close: 2nd or 3rd; miss), yours and,
with **Generated cases** on, ones made from the library. **This one** on a result saves the
search and that scene as a case; **It's not in my library** saves one that should find
nothing strongly. The panel's last search is already in its box. Moving a slider saves the
weights and runs both again. Cases and weights are kept by Stash, in falcon.sqlite.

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
| `panel.js` | the panel's frame in the page: launcher, bar, dragging, the toasts' slot (classic script, top frame) |
| `lib.js` | pure logic, tested: magnet names, torrent detection, base64, requests |
| `match.js` | pure logic of the library search, tested: requests, wording, hit rates |
| `stash.js` | settings and the calls to Stash |
| `panel.html`, `bench.html` | the two pages Vite builds |
| `src/panel-page.jsx`, `src/bench-page.jsx` | the panel, and the tuning and test bench tab |
| `src/components/` | the search box, the two kinds of results, the settings, verdict colours; `ui/` is shadcn/ui's, added with `pnpm dlx shadcn@latest add <name>` |
| `src/view.js` | the pages' own pure logic, tested |
| `src/index.css` | the theme: the fork's PB Blackhole theme (`ui/v2.5/src/styles/themes/_pb.scss`) as shadcn variables. `panel.js` and `content.js` repeat the colours |
| `vite.config.js`, `static-files.js` | the build; the second lists what's copied into `dist/` unchanged |
| `icons/falcon.svg` | the logo; `icons/make-icons.py` redraws the PNGs and the Stash UI's icon from it (Pillow) |

Tests: `pnpm --dir falcon/extension test` (Node 22).
