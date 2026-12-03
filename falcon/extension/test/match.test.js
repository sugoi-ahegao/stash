import assert from "node:assert/strict";
import { test } from "node:test";

import {
  changedKnobs,
  fileLine,
  listedCases,
  markText,
  matchRequest,
  rates,
  sceneUrl,
  summaryLine,
  understoodLines,
} from "../match.js";

test("matchRequest sends the key, and a body only with one", () => {
  const post = matchRequest({ stashUrl: "http://stash:9999/", apiKey: "k" }, "POST", "", { query: "a b" });
  assert.equal(post.url, "http://stash:9999/falcon/api/match");
  assert.deepEqual(post.init.headers, { "Content-Type": "application/json", ApiKey: "k" });
  assert.equal(post.init.body, '{"query":"a b"}');
  const del = matchRequest({}, "DELETE", "/cases/3");
  assert.equal(del.url, "http://localhost:9999/falcon/api/match/cases/3");
  assert.deepEqual(del.init, { method: "DELETE", headers: {} });
});

test("sceneUrl links to the scene in Stash", () => {
  assert.equal(sceneUrl("http://stash:9999/", 12), "http://stash:9999/scenes/12");
});

test("fileLine and understoodLines leave out what's unknown", () => {
  assert.equal(fileLine({ height: 0, size: 1024 ** 3 * 1.5, file: "a.mp4" }), "1.50 GB · a.mp4");
  assert.deepEqual(understoodLines({ studios: ["S"], performers: [], dates: ["2024-01-02"], words: [] }), [
    "Studio: S",
    "Date: 2024-01-02",
  ]);
});

const cases = [
  { source: "generated", sceneId: 1, rank: 1, mark: "pass", verdict: "very_likely" },
  { source: "generated", sceneId: 2, rank: 3, mark: "close", verdict: "maybe" },
  { source: "generated", sceneId: 3, rank: 0, mark: "miss", verdict: "none" },
  { source: "mine", sceneId: 0, rank: 0, mark: "pass", verdict: "maybe" },
];

test("rates count found and missing scenes apart", () => {
  assert.deepEqual(rates(cases), { found: 3, first: 1, top3: 2, sure: 1, absent: 1, quiet: 1 });
  assert.equal(summaryLine("Yours", []), "");
  assert.match(summaryLine("All", cases), /1st 33%, top 3 67%.*kept quiet 1 of 1/);
});

test("cases are listed yours first, then the worst", () => {
  assert.deepEqual(
    listedCases(cases).map((c) => c.mark),
    ["pass", "miss", "close", "pass"],
  );
  assert.deepEqual(
    listedCases(cases, true).map((c) => c.mark),
    ["miss", "close"],
  );
  assert.equal(markText(cases[1]), "close: 3");
  assert.equal(markText(cases[2]), "miss");
});

test("only changed weights are stored", () => {
  assert.deepEqual(changedKnobs([{ key: "a", value: 1, default: 1 }, { key: "b", value: 2, default: 3 }]), { b: 2 });
});
