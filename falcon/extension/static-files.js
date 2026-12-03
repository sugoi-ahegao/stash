// What the build copies into dist/ unchanged (vite.config.js). A new import in
// the service worker has to be listed here; test/build.test.js checks it.
export const STATIC_FILES = [
  "manifest.json",
  "background.js",
  "content.js",
  "panel.js",
  "lib.js",
  "stash.js",
  "match.js",
  "icons/falcon-16.png",
  "icons/falcon-32.png",
  "icons/falcon-48.png",
  "icons/falcon-128.png",
];
