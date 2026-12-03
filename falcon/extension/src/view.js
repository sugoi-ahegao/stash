// Pure logic of the panel and the bench page that isn't about Stash's replies
// (those are ../match.js): tested in test/view.test.js.
import { normalizeStashUrl } from "../lib.js";
import { BADGE, fileLine } from "../match.js";

export const TYPE_DELAY_MS = 200;

// The resolution a name states, as a height, or null. Only for comparing with
// the library's file: the search ignores it.
export function inputHeight(query = "") {
  const text = query.toLowerCase();
  const said = (pattern) => text.match(new RegExp(`(?<![a-z0-9])(?:${pattern})(?![a-z0-9])`));
  const lines = said("(\\d{3,4})[pi]");
  if (lines) return Number(lines[1]);
  const size = said("\\d{3,4}x(\\d{3,4})");
  if (size) return Number(size[1]);
  const k = said("([2-8])k");
  if (k) return { 2: 1440, 3: 1600, 4: 2160, 5: 2880, 6: 3160, 7: 3600, 8: 4320 }[k[1]];
  if (said("uhd")) return 2160;
  if (said("qhd")) return 1440;
  if (said("fhd")) return 1080;
  return null;
}

// A height's short name, as Stash's cards name it; the p ones allow a few lines
// cropped off.
const RESOLUTIONS = [
  [3840, "8K"], [3584, "7K"], [3000, "6K"], [2560, "5K"], [1920, "4K"],
  [1368, "1440p"], [1026, "1080p"], [684, "720p"], [513, "540p"], [456, "480p"], [342, "360p"], [228, "240p"],
];

export function resolutionLabel(height) {
  return RESOLUTIONS.find(([least]) => height >= least)?.[1] ?? `${height}p`;
}

// A card's match row: always these four, in this order. tone: good if the
// library has what was typed (or a higher resolution), partial if its studio is
// a sister of the one typed, bad if it has something else (or the typed
// resolution is higher), unknown if nothing was typed or the library doesn't say.
export function pips(match, query, understood = {}) {
  const tone = (typed, known, same) => (!typed || !known ? "unknown" : same ? "good" : "bad");
  // a sister studio is related to the one typed, but isn't it
  const sister = match.chips?.some((c) => c.kind === "studio" && c.text.includes(", sister of "));
  const studio = Boolean(match.hits?.studio);
  const performer = Boolean(match.hits?.performers?.length);
  const typedHeight = inputHeight(query);
  const label = match.height > 0 ? resolutionLabel(match.height) : null;
  const asGood = label && typedHeight && (resolutionLabel(typedHeight) === label || match.height > typedHeight);
  return [
    {
      key: "studio",
      label: "Studio",
      tone: sister ? "partial" : studio ? "good" : tone(understood.studios?.length, match.studio, false),
      detail: match.studio || "no studio",
    },
    {
      key: "performer",
      label: "Perf.",
      tone: performer ? "good" : tone(understood.performers?.length, match.performers?.length, false),
      detail: match.performers?.join(", ") || "no performers",
    },
    {
      key: "date",
      label: "Date",
      tone: tone(understood.dates?.length, match.date, understood.dates?.includes(match.date)),
      detail: match.date || "no date",
    },
    { key: "resolution", label: label ?? "Res.", tone: tone(typedHeight, label, asGood), detail: label ? `yours: ${label}` : "resolution unknown" },
  ];
}

// The "Start downloads right away" switch: the other way round from the stored
// startStopped. serverDefault is null until read; override is true or false when
// set here, null to follow the server.
export function startView(override, serverDefault) {
  const overridden = override !== null;
  return {
    startNow: !(override ?? serverDefault ?? false),
    overridden,
    note: overridden ? null : serverDefault === null ? "Falcon's server setting not read." : "Following Falcon's server setting.",
  };
}

// The line under a result's title. performers: whether to name them.
export function detailLine({ studio, date, performers = [] }, withPerformers = false) {
  return [studio, date, withPerformers && performers.join(", ")].filter(Boolean).join(" · ");
}

// What hovering a panel result says: how sure Stash is, why, and the file.
export function hoverText(match) {
  return [BADGE[match.verdict], match.chips?.map((c) => c.text).join(", "), fileLine(match)].filter(Boolean).join("\n");
}

// A scene's screenshot. An <img> can't send the ApiKey header, so the key goes
// in the query, which Stash accepts.
export function thumbnailUrl({ stashUrl, apiKey }, sceneId) {
  const query = apiKey ? `?apikey=${encodeURIComponent(apiKey)}` : "";
  return `${normalizeStashUrl(stashUrl)}/scene/${Number(sceneId)}/screenshot${query}`;
}

export function formSettings({ stashUrl, apiKey }) {
  return { stashUrl: normalizeStashUrl(stashUrl), apiKey: apiKey.trim() };
}

export function testMessage(defaults) {
  return `ok: Stash answered (downloads start right away by default: ${defaults.startStopped ? "no" : "yes"})`;
}

export function knobText({ value, default: initial }) {
  return value === initial ? `${value}` : `${value} (default ${initial})`;
}

// Calls fn once, ms after the last call.
export function debounced(fn, ms) {
  let timer;
  const call = (...args) => {
    clearTimeout(timer);
    timer = setTimeout(fn, ms, ...args);
  };
  call.cancel = () => clearTimeout(timer);
  return call;
}

// One run at a time: a call during a run asks for one more after it.
export function oneAtATime(run) {
  let running = false;
  let again = false;
  return async () => {
    if (running) {
      again = true;
      return;
    }
    running = true;
    try {
      do {
        again = false;
        await run();
      } while (again);
    } finally {
      running = false;
    }
  };
}
