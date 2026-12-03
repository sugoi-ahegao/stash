import assert from "node:assert/strict";
import { test } from "node:test";

import {
  debounced,
  detailLine,
  formSettings,
  hoverText,
  knobText,
  oneAtATime,
  startView,
  testMessage,
  thumbnailUrl,
} from "../src/view.js";

test("startView is the stored startStopped the other way round, following the server until overridden", () => {
  assert.deepEqual(startView(null, null), { startNow: true, overridden: false, note: "Falcon's server setting not read." });
  assert.deepEqual(startView(null, true), { startNow: false, overridden: false, note: "Following Falcon's server setting." });
  assert.deepEqual(startView(false, true), { startNow: true, overridden: true, note: null });
});

test("a result's lines leave out what's unknown", () => {
  const match = { studio: "S", date: "", performers: ["P", "Q"], verdict: "maybe", chips: [{ text: "studio" }], file: "f.mp4" };
  assert.equal(detailLine(match), "S");
  assert.equal(detailLine(match, true), "S · P, Q");
  assert.equal(hoverText(match), "maybe\nstudio\nf.mp4");
});

test("thumbnailUrl carries the key in the query", () => {
  assert.equal(thumbnailUrl({ stashUrl: "http://stash:9999/", apiKey: "" }, 7), "http://stash:9999/scene/7/screenshot");
  assert.equal(thumbnailUrl({ stashUrl: "http://s", apiKey: "a+b" }, 7), "http://s/scene/7/screenshot?apikey=a%2Bb");
});

test("debounced calls once, with the last arguments", async () => {
  const seen = [];
  const call = debounced((x) => seen.push(x), 5);
  call(1);
  call(2);
  await new Promise((resolve) => setTimeout(resolve, 20));
  call(3);
  call.cancel();
  await new Promise((resolve) => setTimeout(resolve, 20));
  assert.deepEqual(seen, [2]);
});

test("formSettings tidies what was typed", () => {
  assert.deepEqual(formSettings({ stashUrl: " http://stash:9998/ ", apiKey: " k " }), {
    stashUrl: "http://stash:9998",
    apiKey: "k",
  });
  assert.equal(formSettings({ stashUrl: "", apiKey: "" }).stashUrl, "http://localhost:9999");
});

test("testMessage and knobText word their values", () => {
  assert.equal(testMessage({ startStopped: true }), "ok: Stash answered (downloads start right away by default: no)");
  assert.equal(knobText({ value: 3, default: 3 }), "3");
  assert.equal(knobText({ value: 5, default: 3 }), "5 (default 3)");
});

test("oneAtATime runs once more after calls made during a run", async () => {
  let runs = 0;
  let release;
  const run = oneAtATime(async () => {
    runs += 1;
    if (runs === 1) await new Promise((resolve) => (release = resolve));
  });
  const first = run();
  await run();
  await run();
  assert.equal(runs, 1);
  release();
  await first;
  assert.equal(runs, 2);
});

test("oneAtATime runs again after a failure", async () => {
  let fail = true;
  const run = oneAtATime(async () => {
    if (fail) throw new Error("no");
  });
  await assert.rejects(run(), /no/);
  fail = false;
  await run();
});
