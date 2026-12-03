import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import { test } from "node:test";

import { STATIC_FILES } from "../static-files.js";

const at = (file) => new URL(`../${file}`, import.meta.url);
const read = (file) => readFileSync(at(file), "utf8");

test("every file the build copies exists", () => {
  for (const file of STATIC_FILES) assert.ok(existsSync(at(file)), file);
});

test("the build copies all the service worker imports, and what the manifest names", () => {
  const seen = new Set();
  const visit = (file) => {
    if (seen.has(file)) return;
    seen.add(file);
    assert.ok(STATIC_FILES.includes(file), `${file} is imported but not copied`);
    for (const [, path] of read(file).matchAll(/from "\.\/([^"]+)"/g)) visit(path);
  };
  const manifest = JSON.parse(read("manifest.json"));
  visit(manifest.background.service_worker);
  for (const file of [...manifest.content_scripts.flatMap((c) => c.js), ...Object.values(manifest.icons)]) {
    assert.ok(STATIC_FILES.includes(file), file);
  }
});
