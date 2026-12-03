// Pure logic for "do I already have this?" (the panel's search bar, and the test
// bench and tuning page): requests and wording. The matching itself is Stash's
// (/falcon/api/match).
import { headers, normalizeStashUrl } from "./lib.js";

export function matchRequest({ stashUrl, apiKey } = {}, method, path = "", body) {
  const init = { method, headers: headers(apiKey, body !== undefined) };
  if (body !== undefined) init.body = JSON.stringify(body);
  return { url: `${normalizeStashUrl(stashUrl)}/falcon/api/match${path}`, init };
}

export function sceneUrl(stashUrl, sceneId) {
  return `${normalizeStashUrl(stashUrl)}/scenes/${Number(sceneId)}`;
}

export const OVERALL = {
  very_likely: "Very likely you have it",
  maybe: "Maybe: check these",
  none: "No match",
};

export const BADGE = {
  very_likely: "very likely have it",
  maybe: "maybe",
  weak: "weak",
};

export function fileLine({ height, size, file } = {}) {
  return [height > 0 && `${height}p`, size > 0 && `${(size / 1024 ** 3).toFixed(2)} GB`, file]
    .filter(Boolean)
    .join(" · ");
}

// What the server recognised in the input, one line per kind.
export function understoodLines(understood = {}) {
  return [
    ["Studio", understood.studios],
    ["Performer", understood.performers],
    ["Date", understood.dates],
    ["Other words", understood.words],
  ]
    .filter(([, values]) => values?.length)
    .map(([label, values]) => `${label}: ${values.join(", ")}`);
}

export function rates(cases) {
  const found = cases.filter((c) => c.sceneId);
  const absent = cases.filter((c) => !c.sceneId);
  return {
    found: found.length,
    first: found.filter((c) => c.rank === 1).length,
    top3: found.filter((c) => c.rank > 0 && c.rank <= 3).length,
    sure: found.filter((c) => c.verdict === "very_likely").length,
    absent: absent.length,
    quiet: absent.filter((c) => c.mark === "pass").length,
  };
}

export function percent(n, of) {
  return of ? `${Math.round((100 * n) / of)}%` : "–";
}

export function summaryLine(label, cases) {
  const r = rates(cases);
  const parts = [
    r.found &&
      `1st ${percent(r.first, r.found)}, top 3 ${percent(r.top3, r.found)}, “very likely” ${percent(r.sure, r.found)} (of ${r.found})`,
    r.absent && `missing scenes kept quiet ${r.quiet} of ${r.absent}`,
  ].filter(Boolean);
  return parts.length ? `${label}: ${parts.join(" · ")}` : "";
}

export function markText({ mark, rank }) {
  if (mark === "pass") return "pass";
  return rank ? `${mark}: ${rank}` : mark;
}

const MARK_ORDER = { miss: 0, close: 1, pass: 2 };

// Yours first (newest first, as sent), then the generated ones worst first.
export function listedCases(cases, failuresOnly = false) {
  const mine = cases.filter((c) => c.source === "mine");
  const made = cases.filter((c) => c.source !== "mine").sort((a, b) => MARK_ORDER[a.mark] - MARK_ORDER[b.mark]);
  return [...mine, ...made].filter((c) => !failuresOnly || c.mark !== "pass");
}

export function byShape(cases) {
  const shapes = new Map();
  for (const c of cases) {
    if (!shapes.has(c.shape)) shapes.set(c.shape, []);
    shapes.get(c.shape).push(c);
  }
  return shapes;
}

// The tuned weights to store: the ones that differ from their default.
export function changedKnobs(knobs) {
  return Object.fromEntries(knobs.filter((k) => k.value !== k.default).map((k) => [k.key, k.value]));
}
