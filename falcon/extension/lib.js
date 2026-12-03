// Pure logic: no chrome.* calls, so `node --test` can run it.

export const DEFAULT_STASH_URL = "http://localhost:9999";

export function normalizeStashUrl(url) {
  const trimmed = String(url ?? "").trim().replace(/\/+$/, "");
  return trimmed || DEFAULT_STASH_URL;
}

export function isMagnet(href) {
  return typeof href === "string" && /^magnet:/i.test(href);
}

// The magnet's display name (its dn parameter), or null.
export function magnetName(magnet) {
  if (!isMagnet(magnet)) return null;
  const query = magnet.slice(magnet.indexOf("?") + 1);
  if (query === magnet) return null;
  try {
    const name = new URLSearchParams(query).get("dn");
    return name?.trim() || null;
  } catch {
    return null;
  }
}

export function isBlobOrData(url) {
  return /^(blob|data):/i.test(url ?? "");
}

export const TORRENT_MIMES = ["application/x-bittorrent"];

function endsWithTorrent(text) {
  return /\.torrent$/i.test(text ?? "");
}

function urlPathEndsWithTorrent(url) {
  if (!url || isBlobOrData(url)) return false;
  try {
    return endsWithTorrent(decodeURIComponent(new URL(url).pathname));
  } catch {
    return /\.torrent([?#]|$)/i.test(url);
  }
}

// How far before the session's start a download may have started and still
// count: the first event can wake the worker a moment after the download began.
export const SESSION_GRACE_MS = 5000;

// Whether a download started during this browser session of the extension
// (sessionStart: ms, set when the browser or the extension started). Downloads
// from before (history re-reported, a download resumed after a restart or a
// restored session, one running while the extension was reloaded) are never
// sent: only torrents the extension saw start.
export function startedThisSession(item, sessionStart) {
  const started = Date.parse(item?.startTime ?? "");
  if (!Number.isFinite(started) || !Number.isFinite(sessionStart)) return false;
  return started >= sessionStart - SESSION_GRACE_MS;
}

// Takes a chrome.downloads DownloadItem (or the fields of one). At onCreated
// the filename is often still empty, so the mime and URL count as much as it.
export function isTorrentDownload(item) {
  if (!item) return false;
  const mime = String(item.mime ?? "").split(";")[0].trim().toLowerCase();
  return (
    TORRENT_MIMES.includes(mime) ||
    endsWithTorrent(item.filename) ||
    urlPathEndsWithTorrent(item.url) ||
    urlPathEndsWithTorrent(item.finalUrl)
  );
}

// A bencoded dictionary with an info key. Catches a login page or error page
// served instead of the torrent.
export function looksLikeTorrent(bytes) {
  if (!bytes || bytes.length < 8 || bytes[0] !== 0x64 /* d */) return false;
  const needle = [0x34, 0x3a, 0x69, 0x6e, 0x66, 0x6f]; // "4:info"
  outer: for (let i = 1; i <= bytes.length - needle.length; i++) {
    for (let j = 0; j < needle.length; j++) {
      if (bytes[i + j] !== needle[j]) continue outer;
    }
    return true;
  }
  return false;
}

export function toBase64(input) {
  const bytes = input instanceof Uint8Array ? input : new Uint8Array(input);
  let binary = "";
  const chunk = 0x8000;
  for (let i = 0; i < bytes.length; i += chunk) {
    binary += String.fromCharCode.apply(null, bytes.subarray(i, i + chunk));
  }
  return btoa(binary);
}

export function basename(path) {
  return String(path ?? "").split(/[\\/]/).pop() || "";
}

// filename*=UTF-8''… wins over filename="…", as in RFC 6266.
export function filenameFromContentDisposition(header) {
  if (!header) return null;
  const extended = header.match(/filename\*\s*=\s*([^']*)'[^']*'([^;]+)/i);
  if (extended) {
    try {
      return basename(decodeURIComponent(extended[2].trim().replace(/^"|"$/g, ""))) || null;
    } catch {
      // fall through to the plain parameter
    }
  }
  const quoted = header.match(/filename\s*=\s*"((?:[^"\\]|\\.)*)"/i);
  if (quoted) return basename(quoted[1].replace(/\\(.)/g, "$1")) || null;
  const bare = header.match(/filename\s*=\s*([^;]+)/i);
  if (bare) return basename(bare[1].trim()) || null;
  return null;
}

function urlFilename(url) {
  if (!url || isBlobOrData(url)) return null;
  try {
    return basename(decodeURIComponent(new URL(url).pathname)) || null;
  } catch {
    return null;
  }
}

// The best filename known: the response header, then the download's own
// filename (empty at onCreated), then the URL's last path segment.
export function pickFilename({ contentDisposition, filename, url, finalUrl } = {}) {
  const name =
    filenameFromContentDisposition(contentDisposition) ||
    basename(filename) ||
    urlFilename(finalUrl) ||
    urlFilename(url) ||
    "download";
  return endsWithTorrent(name) ? name : `${name}.torrent`;
}

export function headers(apiKey, json) {
  const result = {};
  if (json) result["Content-Type"] = "application/json";
  if (apiKey) result.ApiKey = apiKey;
  return result;
}

export function buildDefaultsRequest({ stashUrl, apiKey } = {}) {
  return {
    url: `${normalizeStashUrl(stashUrl)}/falcon/api/defaults`,
    init: { method: "GET", headers: headers(apiKey, false) },
  };
}

// One of magnet or torrent (base64). startStopped is sent only when it is a
// boolean, so an absent override leaves the choice to the server.
export function buildAddRequest({ stashUrl, apiKey } = {}, { magnet, torrent, filename, startStopped } = {}) {
  if (!magnet === !torrent) throw new Error("give exactly one of magnet or torrent");
  const body = magnet ? { magnet } : { torrent };
  if (torrent && filename) body.filename = filename;
  if (typeof startStopped === "boolean") body.startStopped = startStopped;
  return {
    url: `${normalizeStashUrl(stashUrl)}/falcon/api/add`,
    init: { method: "POST", headers: headers(apiKey, true), body: JSON.stringify(body) },
  };
}

// Turns a non-2xx response body into a message: {"error": …} if it is one,
// else the text, else the status.
export function errorMessage(status, text) {
  const body = String(text ?? "").trim();
  if (body) {
    try {
      const parsed = JSON.parse(body);
      if (parsed && typeof parsed.error === "string" && parsed.error) return parsed.error;
    } catch {
      // not JSON
    }
    if (!/^\s*</.test(body)) return body.length > 300 ? `${body.slice(0, 300)}…` : body;
  }
  return `HTTP ${status}`;
}

// The message for one send. result is the server's reply on success.
export function notificationFor({ result, error, magnet, filename }) {
  if (error) {
    const name = magnetName(magnet) || filename;
    const message = String(error?.message ?? error);
    return { level: "error", title: "Falcon: not added", message: name ? `${name}\n${message}` : message };
  }
  const name = result?.name || magnetName(magnet) || filename || "torrent";
  let message = result?.savePath || "";
  if (result?.startStopped) message += message ? " (stopped)" : "Added stopped";
  const already = Boolean(result?.alreadyThere);
  const note = { level: "ok", title: `${already ? "Already on the Pi" : "Added to Pi"}: ${name}`, message };
  // With a hash, the toast links to the torrent on Stash's Falcon page, and
  // shows where it will be copied to when it's done.
  if (result?.hash) {
    note.hash = result.hash;
    note.name = name;
    note.state = already ? "already" : result.startStopped ? "stopped" : "added";
  }
  if (note.hash && Array.isArray(result.destinations) && result.destinations.length) {
    note.destinations = result.destinations.map(String);
    // the default destination, already planned by the server
    if (result.planned && note.destinations.includes(String(result.planned))) {
      note.planned = String(result.planned);
    }
  }
  return note;
}

// How long a toast stays: errors and ones that link to a torrent stay longer.
export const TOAST_MS = { ok: 5000, error: 20000, linked: 15000 };

// The message the service worker sends to a tab's content script.
export function toastFor(note) {
  const level = note?.level === "error" ? "error" : "ok";
  const toast = {
    type: "falcon-toast",
    level,
    title: String(note?.title ?? ""),
    message: String(note?.message ?? ""),
    durationMs: TOAST_MS[level],
  };
  if (level === "ok" && note?.hash) {
    toast.hash = note.hash;
    toast.name = note.name ?? "";
    toast.state = note.state ?? "added";
    toast.destinations = note.destinations ?? [];
    toast.planned = note.planned ?? "";
    toast.durationMs = TOAST_MS.linked;
  }
  return toast;
}

// Stash's Falcon page, at one torrent.
export function falconPageUrl(stashUrl, hash) {
  return `${normalizeStashUrl(stashUrl)}/falcon?hash=${encodeURIComponent(hash)}`;
}

// PUT (plan to a destination) or DELETE (no copy) a torrent's planned copy.
export function buildPlanRequest({ stashUrl, apiKey } = {}, { hash, destination, name } = {}) {
  if (!hash) throw new Error("no torrent hash");
  const url = `${normalizeStashUrl(stashUrl)}/falcon/api/torrents/${encodeURIComponent(hash)}/plan`;
  if (!destination) return { url, init: { method: "DELETE", headers: headers(apiKey, false) } };
  return {
    url,
    init: { method: "PUT", headers: headers(apiKey, true), body: JSON.stringify({ destination, name: name || "" }) },
  };
}

// What the toast says after a pick: the server's reply to a plan request
// (null for a cleared plan), or the error.
export function planStatus(destination, reply, error) {
  if (error) return { ok: false, text: `Couldn't plan the copy: ${String(error?.message ?? error)}` };
  if (!destination) return { ok: true, text: "No copy" };
  if (reply?.copy) return { ok: true, text: `Finished already: copying to ${destination} now` };
  return { ok: true, text: `Will copy to ${destination} when done` };
}

// The toolbar badge, a fallback for tabs that can't show a toast.
export function badgeFor(level) {
  return level === "error"
    ? { text: "!", color: "#c62828", clearAfterMs: TOAST_MS.error }
    : { text: "\u2713", color: "#2e7d32", clearAfterMs: TOAST_MS.ok };
}

// Converts a path from DownloadItem.filename to a file: URL.
export function pathToFileUrl(path) {
  const unix = String(path).replaceAll("\\", "/");
  if (unix.startsWith("//")) {
    return "file:" + unix.split("/").map(encodeURIComponent).join("/");
  }
  const segments = unix
    .split("/")
    .map((segment, index) => (index === 0 && /^[A-Za-z]:$/.test(segment) ? segment : encodeURIComponent(segment)));
  const joined = segments.join("/");
  return joined.startsWith("/") ? `file://${joined}` : `file:///${joined}`;
}
