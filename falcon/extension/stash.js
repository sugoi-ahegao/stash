// Settings in chrome.storage.local and the calls to Stash. Shared by the
// service worker, the panel and the bench page.
import { DEFAULT_STASH_URL, buildAddRequest, buildDefaultsRequest, buildPlanRequest, errorMessage } from "./lib.js";
import { matchRequest } from "./match.js";

// startStoppedOverride: true or false when set in the panel, absent otherwise.
export async function getSettings() {
  const stored = await chrome.storage.local.get(["stashUrl", "apiKey", "startStoppedOverride"]);
  return {
    stashUrl: stored.stashUrl || DEFAULT_STASH_URL,
    apiKey: stored.apiKey || "",
    startStoppedOverride: typeof stored.startStoppedOverride === "boolean" ? stored.startStoppedOverride : null,
  };
}

async function call({ url, init }) {
  let response;
  try {
    response = await fetch(url, { ...init, cache: "no-store" });
  } catch (error) {
    throw new Error(`can't reach Stash at ${new URL(url).origin} (${error.message})`);
  }
  const text = await response.text();
  if (!response.ok) throw new Error(errorMessage(response.status, text));
  if (response.status === 204) return null;
  try {
    return JSON.parse(text);
  } catch {
    throw new Error("Stash answered with something other than JSON. Is the URL right?");
  }
}

export function fetchDefaults(settings) {
  return call(buildDefaultsRequest(settings));
}

export function addTorrent(settings, payload) {
  return call(buildAddRequest(settings, payload));
}

// Plans the torrent's copy to destination, or clears the plan if there is none.
export function planCopy(settings, plan) {
  return call(buildPlanRequest(settings, plan));
}

// "Do I already have this?" and its test bench (match.js).
export const stashMatch = (settings) => ({
  search: (query) => call(matchRequest(settings, "POST", "", { query })),
  bench: (generated) => call(matchRequest(settings, "POST", "/bench", { generated })),
  saveCase: (query, sceneId) => call(matchRequest(settings, "POST", "/cases", { query, sceneId })),
  deleteCase: (id) => call(matchRequest(settings, "DELETE", `/cases/${Number(id)}`)),
  generateCases: () => call(matchRequest(settings, "POST", "/cases/generate", {})),
  tuning: () => call(matchRequest(settings, "GET", "/tuning")),
  saveTuning: (values) => call(matchRequest(settings, "PUT", "/tuning", { values })),
});
