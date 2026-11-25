// Service worker: sends magnets (from content.js) and .torrent downloads to
// Stash's Falcon API, and shows the outcome as a toast in the tab it came
// from (content.js draws it), with the toolbar badge as a fallback.
//
// A torrent download takes one of two routes, remembered per download id:
//   "fetch": cancelled and erased at once, then fetched again here with the
//            site's cookies and sent as base64.
//   "file":  left to finish (blob:/data: URLs, or a fetch that failed), then
//            read from disk through file://, sent, and deleted.
//
// Only downloads that started in this session count (startedThisSession):
// session storage is cleared when the browser restarts and when the extension is
// reloaded, so a download from before either is left alone, however Edge
// reports it (resumed, restored, or re-sent from its history).
import {
  isBlobOrData,
  isTorrentDownload,
  looksLikeTorrent,
  badgeFor,
  notificationFor,
  planStatus,
  pathToFileUrl,
  pickFilename,
  startedThisSession,
  toastFor,
  toBase64,
} from "./lib.js";
import { addTorrent, getSettings, planCopy } from "./stash.js";

const FILE_ACCESS_OFF =
  'Turn on "Allow access to file URLs" for Falcon in edge://extensions to send downloads it can\'t fetch itself.';

// ---- this session's start ---------------------------------------------------

const SESSION_KEY = "sessionStart";
let sessionStartMs;

// The time this session started: set once per browser session or extension
// load, at onStartup/onInstalled, or by the first event if that comes first.
async function sessionStart() {
  if (sessionStartMs !== undefined) return sessionStartMs;
  const stored = (await chrome.storage.session.get(SESSION_KEY))[SESSION_KEY];
  if (Number.isFinite(stored)) {
    sessionStartMs = stored;
  } else {
    sessionStartMs = Date.now();
    await chrome.storage.session.set({ [SESSION_KEY]: sessionStartMs });
  }
  return sessionStartMs;
}

const markSession = () => sessionStart().catch((error) => console.error("falcon: session start", error));
chrome.runtime.onStartup.addListener(markSession);
chrome.runtime.onInstalled.addListener(markSession);

async function isFresh(item) {
  if (startedThisSession(item, await sessionStart())) return true;
  console.info("falcon: ignoring a download from before this session", item?.id, item?.filename || item?.url);
  return false;
}

// ---- per-download route, kept in memory and in session storage -----------
// Memory makes the check-and-set synchronous, so two events for one download
// can't both claim it; session storage survives the worker being stopped.

const routes = new Map();
const routeKey = (id) => `dl:${id}`;

async function routeOf(id) {
  if (routes.has(id)) return routes.get(id);
  const key = routeKey(id);
  const stored = (await chrome.storage.session.get(key))[key];
  if (stored) routes.set(id, stored);
  return stored;
}

function setRoute(id, route) {
  routes.set(id, route);
  return chrome.storage.session.set({ [routeKey(id)]: route });
}

// Claims a download for a route. False if something already claimed it.
async function claim(id, route) {
  if (routes.has(id)) return false;
  routes.set(id, route); // synchronous, before any await
  const key = routeKey(id);
  const stored = (await chrome.storage.session.get(key))[key];
  if (stored) {
    routes.set(id, stored);
    return false;
  }
  await chrome.storage.session.set({ [key]: route });
  return true;
}

// URLs this worker re-downloads itself after a failed fetch, with the tab the
// original came from. Their new download must be let through, not cancelled.
const passthroughUrls = new Map();

// ---- the tab a download came from ----------------------------------------
// A download doesn't say which tab started it. It starts from the tab in
// front, so that tab is noted when the download is first seen.

const tabKey = (id) => `tab:${id}`;

async function noteTab(id, tabId) {
  const key = tabKey(id);
  if ((await chrome.storage.session.get(key))[key] !== undefined) return;
  if (tabId === undefined) {
    const [tab] = await chrome.tabs.query({ active: true, lastFocusedWindow: true }).catch(() => []);
    tabId = tab?.id ?? -1;
  }
  await chrome.storage.session.set({ [key]: tabId });
}

async function tabOf(id) {
  const key = tabKey(id);
  const tabId = (await chrome.storage.session.get(key))[key];
  return typeof tabId === "number" && tabId >= 0 ? tabId : undefined;
}

// ---- sending -------------------------------------------------------------

let badgeTimer;

async function setBadge(level) {
  const badge = badgeFor(level);
  try {
    await chrome.action.setBadgeBackgroundColor({ color: badge.color });
    await chrome.action.setBadgeText({ text: badge.text });
  } catch (error) {
    console.warn("falcon: could not set the badge", error);
  }
  clearTimeout(badgeTimer);
  badgeTimer = setTimeout(() => chrome.action.setBadgeText({ text: "" }).catch(() => {}), badge.clearAfterMs);
}

// Shows a result in the page (top frame) of tabId, and on the badge. A tab
// without content.js (edge:// pages, the PDF viewer, a closed tab) gets only
// the badge.
async function notify(note, tabId) {
  await setBadge(note.level);
  if (tabId === undefined) {
    console.info("falcon:", note.title, note.message);
    return;
  }
  try {
    await chrome.tabs.sendMessage(tabId, toastFor(note), { frameId: 0 });
  } catch (error) {
    console.info("falcon: no toast in tab", tabId, error?.message, note.title, note.message);
  }
}

// Sends one magnet or torrent and reports it. Returns whether Stash took it.
async function send(payload, filename, tabId) {
  try {
    const settings = await getSettings();
    const startStopped = settings.startStoppedOverride ?? undefined;
    const result = await addTorrent(settings, { ...payload, startStopped });
    await notify(notificationFor({ result, magnet: payload.magnet, filename }), tabId);
    return true;
  } catch (error) {
    await notify(notificationFor({ error, magnet: payload.magnet, filename }), tabId);
    return false;
  }
}

// ---- the fetch route -----------------------------------------------------

async function fetchTorrent(item) {
  const response = await fetch(item.url, { credentials: "include", cache: "no-store" });
  if (!response.ok) throw new Error(`HTTP ${response.status}`);
  const bytes = new Uint8Array(await response.arrayBuffer());
  if (!looksLikeTorrent(bytes)) throw new Error("the response is not a .torrent");
  const filename = pickFilename({
    contentDisposition: response.headers.get("Content-Disposition"),
    filename: item.filename,
    url: item.url,
    finalUrl: item.finalUrl,
  });
  return { bytes, filename };
}

// Downloads the URL again, this time letting it finish, for the file route.
async function redownload(item, reason) {
  const tabId = await tabOf(item.id);
  passthroughUrls.set(item.url, tabId ?? -1);
  try {
    await chrome.downloads.download({ url: item.url });
  } catch (error) {
    passthroughUrls.delete(item.url);
    await notify(
      notificationFor({
        error: `couldn't fetch the torrent (${reason}) or download it again (${error.message})`,
        filename: pickFilename(item),
      }),
      tabId,
    );
  }
}

async function takeOver(item) {
  try {
    await chrome.downloads.cancel(item.id);
  } catch {
    // already finished or gone; checked below
  }
  const [now] = await chrome.downloads.search({ id: item.id });
  if (now?.state === "complete" && now.exists !== false) {
    // It finished before the cancel landed: the file is on disk, use it.
    await setRoute(item.id, "file");
    await sendFile(now);
    return;
  }
  await chrome.downloads.erase({ id: item.id }).catch(() => {});

  let torrent;
  try {
    torrent = await fetchTorrent(item);
  } catch (error) {
    console.warn("falcon: fetch failed, downloading normally instead", item.url, error);
    await redownload(item, error.message);
    return;
  }
  await send({ torrent: toBase64(torrent.bytes), filename: torrent.filename }, torrent.filename, await tabOf(item.id));
}

// ---- the file route ------------------------------------------------------

async function sendFile(item) {
  const filename = pickFilename({ filename: item.filename, url: item.url, finalUrl: item.finalUrl });
  await setRoute(item.id, "done");
  const tabId = await tabOf(item.id);

  if (!(await chrome.extension.isAllowedFileSchemeAccess())) {
    await notify(notificationFor({ error: `${FILE_ACCESS_OFF} It was saved to ${item.filename}`, filename }), tabId);
    return;
  }

  let bytes;
  try {
    const response = await fetch(pathToFileUrl(item.filename));
    bytes = new Uint8Array(await response.arrayBuffer());
  } catch (error) {
    await notify(notificationFor({ error: `couldn't read ${item.filename}: ${error.message}`, filename }), tabId);
    return;
  }
  if (!looksLikeTorrent(bytes)) {
    await notify(notificationFor({ error: `${item.filename} is not a .torrent; left as it is`, filename }), tabId);
    return;
  }

  if (await send({ torrent: toBase64(bytes), filename }, filename, tabId)) {
    await chrome.downloads.removeFile(item.id).catch((error) => console.warn("falcon: removeFile", error));
    await chrome.downloads.erase({ id: item.id }).catch(() => {});
  }
  // On failure the file stays where it was downloaded, so nothing is lost.
}

// ---- detection -----------------------------------------------------------

async function consider(item) {
  if (!item) return;
  if (!(await isFresh(item))) return;
  // Our re-download after a failed fetch (both sets live in memory only, as
  // long as this worker; the original download is already in `routes`).
  if (passthroughUrls.has(item.url) && !routes.has(item.id)) {
    await noteTab(item.id, passthroughUrls.get(item.url));
    passthroughUrls.delete(item.url);
    if (await claim(item.id, "file")) {
      if (item.state === "complete") await sendFile(item);
    }
    return;
  }
  if (!isTorrentDownload(item)) return;
  if (item.state === "interrupted") return;
  await noteTab(item.id);

  if (isBlobOrData(item.url) || isBlobOrData(item.finalUrl) || !/^https?:/i.test(item.url)) {
    if (await claim(item.id, "file")) {
      if (item.state === "complete") await sendFile(item);
    }
    return;
  }

  if (await claim(item.id, "fetch")) await takeOver(item);
}

// Listeners are registered at the top level so their events wake the worker.

// onCreated has the URL and usually the mime, but often not the filename yet.
chrome.downloads.onCreated.addListener((item) => {
  consider(item).catch((error) => console.error("falcon: onCreated", error));
});

// onDeterminingFilename has the final filename (from Content-Disposition).
// The name is never changed: suggest() is called straight away.
chrome.downloads.onDeterminingFilename.addListener((item, suggest) => {
  suggest();
  consider(item).catch((error) => console.error("falcon: onDeterminingFilename", error));
});

chrome.downloads.onChanged.addListener((delta) => {
  (async () => {
    const route = await routeOf(delta.id);
    if (delta.state?.current === "complete") {
      if (route && route !== "file") return;
      const [item] = await chrome.downloads.search({ id: delta.id });
      if (!item) return;
      if (route === "file") await sendFile(item);
      // Last resort: a torrent of this session nothing caught earlier (e.g. the
      // worker missed its start). The file is on disk, so send that.
      else if (isTorrentDownload(item) && (await isFresh(item)) && (await claim(item.id, "file")))
        await sendFile(item);
    } else if (delta.filename?.current && !route) {
      const [item] = await chrome.downloads.search({ id: delta.id });
      await consider(item);
    }
  })().catch((error) => console.error("falcon: onChanged", error));
});

// A destination picked (or "No copy") on a toast: plan the copy and answer
// the toast with what to show.
chrome.runtime.onMessage.addListener((message, sender, sendResponse) => {
  if (sender.id !== chrome.runtime.id || message?.type !== "falcon-plan") return;
  (async () => {
    const { hash, destination, name } = message;
    try {
      const reply = await planCopy(await getSettings(), { hash, destination, name });
      sendResponse(planStatus(destination, reply));
    } catch (error) {
      sendResponse(planStatus(destination, null, error));
    }
  })();
  return true; // answers asynchronously
});

chrome.runtime.onMessage.addListener((message, sender) => {
  if (sender.id !== chrome.runtime.id || message?.type !== "magnet") return;
  if (typeof message.magnet === "string" && /^magnet:/i.test(message.magnet)) {
    send({ magnet: message.magnet }, undefined, sender.tab?.id);
  }
});
