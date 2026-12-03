import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

import { STATIC_FILES } from "./static-files.js";

const here = (path) => fileURLToPath(new URL(path, import.meta.url));

// The files that go into dist/ as they are: the manifest, the service worker,
// the content script, the modules the worker imports, and the icons.
const copyStatic = {
  name: "falcon-copy-static",
  buildStart() {
    for (const fileName of STATIC_FILES) {
      this.addWatchFile(here(fileName));
      this.emitFile({ type: "asset", fileName, source: readFileSync(here(fileName)) });
    }
  },
};

// dist/ is the extension Edge loads. Only the panel and the bench page are built.
export default defineConfig({
  root: here("."),
  base: "./",
  plugins: [react(), tailwindcss(), copyStatic],
  resolve: { alias: { "@": here("./src") } },
  build: {
    outDir: "dist",
    emptyOutDir: true,
    target: "chrome116",
    modulePreload: { polyfill: false },
    rollupOptions: { input: { panel: here("panel.html"), bench: here("bench.html") } },
  },
});
