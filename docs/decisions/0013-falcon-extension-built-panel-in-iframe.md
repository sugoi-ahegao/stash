# 0013 — The Falcon extension's pages are built with Vite, and the panel runs in an iframe

Date: 2026-12-03 · Status: accepted

## Context

The extension was a folder Edge loaded as it stood: a hand-written popup, no build, no
dependencies. The library search turned the popup into a panel that stays in the page,
with result cards, settings and a tuning and test bench tab. That is real UI, and hand
written DOM code and CSS were slow to change and to keep looking consistent.

A panel in the page also has to live among arbitrary sites' scripts and styles. It shows
library titles and thumbnails, whose addresses carry the Stash API key.

## Decision

- The panel and the bench page are React, Tailwind v4 and shadcn/ui, built by Vite into
  `falcon/extension/dist/`, which is what Edge loads. The service worker, the content
  scripts and their modules stay plain JavaScript, copied into `dist/` unchanged
  (`falcon/extension/static-files.js`).
- The panel is the extension's own page (`panel.html`) in an iframe that `panel.js` adds to
  the site's page inside a closed shadow root. It isn't React rendered into the page.
- Toasts and the launcher stay plain DOM in a shadow root: they're small, and every page
  would otherwise load React.

## Consequences

- The extension has a build step and `node_modules`. `dist/` is gitignored, and neither
  `scripts/check` nor `scripts/prod ship` builds or tests it: after a change, run
  `pnpm --dir falcon/extension build` in the checkout Edge loads from and reload the
  extension.
- A new module the service worker or a content script uses has to be listed in
  `static-files.js` (`falcon/extension/test/build.test.js` checks the worker's imports).
- The site can't read the results or the key, style the panel or see what's typed. The
  cost: the page and the panel talk by messages, and `panel.html` has to be a
  web-accessible resource.
- Edge identifies an unpacked extension by its folder, so moving from the source folder to
  `dist/` made it a new extension with empty settings.
- The theme's colours are repeated in `panel.js` and `content.js`, which don't go through
  Tailwind.
