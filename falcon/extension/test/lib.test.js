import assert from "node:assert/strict";
import { test } from "node:test";

import {
  buildAddRequest,
  buildDefaultsRequest,
  buildPlanRequest,
  planStatus,
  errorMessage,
  filenameFromContentDisposition,
  isBlobOrData,
  isMagnet,
  isTorrentDownload,
  looksLikeTorrent,
  magnetName,
  normalizeStashUrl,
  badgeFor,
  notificationFor,
  toastFor,
  startedThisSession,
  SESSION_GRACE_MS,
  TOAST_MS,
  pathToFileUrl,
  pickFilename,
  toBase64,
} from "../lib.js";

const enc = (text) => new TextEncoder().encode(text);

test("magnetName reads and decodes dn", () => {
  assert.equal(magnetName("magnet:?xt=urn:btih:abc&dn=Some+Movie%20(2024)"), "Some Movie (2024)");
  assert.equal(magnetName("magnet:?dn=first&xt=urn:btih:abc"), "first");
  assert.equal(magnetName("magnet:?xt=urn:btih:abc"), null);
  assert.equal(magnetName("magnet:?xt=urn:btih:abc&dn="), null);
  assert.equal(magnetName("magnet:"), null);
  assert.equal(magnetName("https://x.org/?dn=no"), null);
  assert.equal(magnetName(undefined), null);
});

test("isMagnet", () => {
  assert.ok(isMagnet("magnet:?xt=urn:btih:abc"));
  assert.ok(isMagnet("MAGNET:?xt=1"));
  assert.ok(!isMagnet("https://example.com/magnet:"));
  assert.ok(!isMagnet(null));
});

test("isTorrentDownload by mime, filename, url and finalUrl", () => {
  assert.ok(isTorrentDownload({ mime: "application/x-bittorrent", url: "https://t.org/get?id=1", filename: "" }));
  assert.ok(isTorrentDownload({ mime: "Application/X-BitTorrent; charset=binary", url: "https://t.org/x" }));
  assert.ok(isTorrentDownload({ mime: "", url: "https://t.org/x", filename: "C:\\Users\\p\\Downloads\\a.TORRENT" }));
  assert.ok(isTorrentDownload({ mime: "", url: "https://t.org/dl/a.torrent?passkey=1" }));
  assert.ok(isTorrentDownload({ mime: "", url: "https://t.org/dl/a%20b.torrent#x" }));
  assert.ok(isTorrentDownload({ url: "https://t.org/download.php?id=3", finalUrl: "https://cdn.t.org/f/a.torrent" }));
  assert.ok(!isTorrentDownload({ mime: "application/zip", url: "https://t.org/a.zip", filename: "/home/a.zip" }));
  assert.ok(!isTorrentDownload({ url: "https://t.org/page?file=a.torrent" }));
  assert.ok(!isTorrentDownload({ url: "blob:https://t.org/1234", filename: "" }));
  assert.ok(isTorrentDownload({ url: "blob:https://t.org/1234", filename: "/dl/a.torrent" }));
  assert.ok(!isTorrentDownload(null));
});

test("isBlobOrData", () => {
  assert.ok(isBlobOrData("blob:https://x/1"));
  assert.ok(isBlobOrData("data:application/x-bittorrent;base64,ZA=="));
  assert.ok(!isBlobOrData("https://x/a.torrent"));
  assert.ok(!isBlobOrData(undefined));
});

test("looksLikeTorrent", () => {
  assert.ok(looksLikeTorrent(enc("d8:announce3:url4:infod4:name1:aee")));
  assert.ok(!looksLikeTorrent(enc("<!doctype html><html>login</html>")));
  assert.ok(!looksLikeTorrent(enc("d3:foo3:bare")));
  assert.ok(!looksLikeTorrent(new Uint8Array()));
});

test("toBase64 matches Buffer for text, binary and large input", () => {
  const all = new Uint8Array(256).map((_, i) => i);
  assert.equal(toBase64(all), Buffer.from(all).toString("base64"));
  assert.equal(toBase64(enc("")), "");
  assert.equal(toBase64(enc("ab")), "YWI=");
  const big = new Uint8Array(200_001).map((_, i) => (i * 31) & 0xff);
  assert.equal(toBase64(big), Buffer.from(big).toString("base64"));
  assert.equal(toBase64(big.buffer), Buffer.from(big).toString("base64"));
});

test("filenameFromContentDisposition", () => {
  assert.equal(filenameFromContentDisposition('attachment; filename="a b.torrent"'), "a b.torrent");
  assert.equal(filenameFromContentDisposition("attachment; filename=a.torrent"), "a.torrent");
  assert.equal(
    filenameFromContentDisposition("attachment; filename=\"fallback.torrent\"; filename*=UTF-8''%C3%A9t%C3%A9.torrent"),
    "été.torrent",
  );
  assert.equal(filenameFromContentDisposition('attachment; filename="../../evil.torrent"'), "evil.torrent");
  assert.equal(filenameFromContentDisposition("inline"), null);
  assert.equal(filenameFromContentDisposition(null), null);
});

test("pickFilename prefers header, then download filename, then URL", () => {
  assert.equal(
    pickFilename({ contentDisposition: 'attachment; filename="h.torrent"', filename: "/d/f.torrent", url: "https://x/u.torrent" }),
    "h.torrent",
  );
  assert.equal(pickFilename({ filename: "C:\\Downloads\\f.torrent", url: "https://x/u.torrent" }), "f.torrent");
  assert.equal(pickFilename({ filename: "", url: "https://x/dl/u%20v.torrent?k=1" }), "u v.torrent");
  assert.equal(pickFilename({ url: "https://x/download.php", finalUrl: "https://cdn/real.torrent" }), "real.torrent");
  assert.equal(pickFilename({ url: "https://x/download.php?id=1" }), "download.php.torrent");
  assert.equal(pickFilename({ url: "blob:https://x/1" }), "download.torrent");
  assert.equal(pickFilename(), "download.torrent");
});

test("normalizeStashUrl", () => {
  assert.equal(normalizeStashUrl(" http://pc:9999/// "), "http://pc:9999");
  assert.equal(normalizeStashUrl(""), "http://localhost:9999");
  assert.equal(normalizeStashUrl(undefined), "http://localhost:9999");
});

test("buildDefaultsRequest sends ApiKey only when set", () => {
  const withKey = buildDefaultsRequest({ stashUrl: "http://pc:9999/", apiKey: "k" });
  assert.equal(withKey.url, "http://pc:9999/falcon/api/defaults");
  assert.deepEqual(withKey.init, { method: "GET", headers: { ApiKey: "k" } });
  const without = buildDefaultsRequest({ stashUrl: "http://pc:9999", apiKey: "" });
  assert.deepEqual(without.init.headers, {});
  assert.equal(buildDefaultsRequest().url, "http://localhost:9999/falcon/api/defaults");
});

test("buildAddRequest: magnet, torrent, startStopped only when boolean", () => {
  const magnet = buildAddRequest({ stashUrl: "http://pc:9999", apiKey: "k" }, { magnet: "magnet:?xt=1" });
  assert.equal(magnet.url, "http://pc:9999/falcon/api/add");
  assert.equal(magnet.init.method, "POST");
  assert.deepEqual(magnet.init.headers, { "Content-Type": "application/json", ApiKey: "k" });
  assert.deepEqual(JSON.parse(magnet.init.body), { magnet: "magnet:?xt=1" });

  const torrent = buildAddRequest({}, { torrent: "ZA==", filename: "a.torrent", startStopped: false });
  assert.deepEqual(torrent.init.headers, { "Content-Type": "application/json" });
  assert.deepEqual(JSON.parse(torrent.init.body), { torrent: "ZA==", filename: "a.torrent", startStopped: false });

  const nullOverride = buildAddRequest({}, { magnet: "magnet:?x", filename: "ignored", startStopped: null });
  assert.deepEqual(JSON.parse(nullOverride.init.body), { magnet: "magnet:?x" });

  assert.throws(() => buildAddRequest({}, {}));
  assert.throws(() => buildAddRequest({}, { magnet: "magnet:?x", torrent: "ZA==" }));
});

test("errorMessage", () => {
  assert.equal(errorMessage(400, '{"error":"bad magnet"}'), "bad magnet");
  assert.equal(errorMessage(401, "Unauthorized\n"), "Unauthorized");
  assert.equal(errorMessage(502, "<html>bad gateway</html>"), "HTTP 502");
  assert.equal(errorMessage(500, ""), "HTTP 500");
  assert.equal(errorMessage(500, '{"error":""}'), '{"error":""}');
});

test("notificationFor names by server name, then dn, then filename", () => {
  const magnet = "magnet:?xt=urn:btih:abc&dn=From+DN";
  assert.deepEqual(notificationFor({ result: { name: "Server", savePath: "/m/2026-11-24" }, magnet }), {
    level: "ok",
    title: "Added to Pi: Server",
    message: "/m/2026-11-24",
  });
  assert.equal(notificationFor({ result: { savePath: "/m" }, magnet }).title, "Added to Pi: From DN");
  assert.equal(notificationFor({ result: { savePath: "/m" }, filename: "f.torrent" }).title, "Added to Pi: f.torrent");
  assert.equal(notificationFor({ result: { savePath: "/m", startStopped: true } }).message, "/m (stopped)");

  const failed = notificationFor({ error: new Error("qBittorrent is down"), magnet });
  assert.equal(failed.title, "Falcon: not added");
  assert.equal(failed.level, "error");
  assert.equal(failed.message, "From DN\nqBittorrent is down");
  assert.equal(notificationFor({ error: "plain" }).message, "plain");
});

test("pathToFileUrl", () => {
  assert.equal(pathToFileUrl("C:\\Users\\p\\Downloads\\a b#1.torrent"), "file:///C:/Users/p/Downloads/a%20b%231.torrent");
  assert.equal(pathToFileUrl("/home/p/a.torrent"), "file:///home/p/a.torrent");
  assert.equal(pathToFileUrl("\\\\nas\\share\\a.torrent"), "file://nas/share/a.torrent");
});

test("toastFor carries the message to the page, errors staying longer", () => {
  const ok = toastFor(notificationFor({ result: { name: "Show", savePath: "/m/2026-11-24" } }));
  assert.deepEqual(ok, {
    type: "falcon-toast",
    level: "ok",
    title: "Added to Pi: Show",
    message: "/m/2026-11-24",
    durationMs: 5000,
  });
  const failed = toastFor(notificationFor({ error: new Error("Stash is down"), filename: "x.torrent" }));
  assert.equal(failed.level, "error");
  assert.equal(failed.title, "Falcon: not added");
  assert.equal(failed.message, "x.torrent\nStash is down");
  assert.ok(failed.durationMs > ok.durationMs);
  assert.equal(toastFor({ title: 1 }).title, "1");
});

test("badgeFor is a green tick or a red bang", () => {
  assert.equal(badgeFor("ok").text, "\u2713");
  assert.equal(badgeFor("ok").color, "#2e7d32");
  assert.equal(badgeFor("error").text, "!");
  assert.equal(badgeFor("error").color, "#c62828");
});

test("a toast for a torrent with a hash offers the destinations and stays", () => {
  const note = notificationFor({
    result: { name: "Show", savePath: "/m", hash: "abc123", destinations: ["E", "F"] },
  });
  assert.equal(note.hash, "abc123");
  const toast = toastFor(note);
  assert.deepEqual(toast.destinations, ["E", "F"]);
  assert.equal(toast.hash, "abc123");
  assert.equal(toast.name, "Show");
  assert.equal(toast.durationMs, TOAST_MS.linked);

  // no hash: a plain toast that goes by itself sooner
  assert.equal(toastFor(notificationFor({ result: { name: "x", hash: "abc", destinations: [] } })).durationMs, TOAST_MS.linked);
  const noHash = toastFor(notificationFor({ result: { name: "x", hash: "", destinations: ["E"] } }));
  assert.equal(noHash.destinations, undefined);
  assert.equal(noHash.durationMs, 5000);
});

test("a toast for a torrent planned to the default pre-selects it and goes by itself", () => {
  const toast = toastFor(notificationFor({
    result: { name: "Show", savePath: "/m", hash: "abc123", destinations: ["E", "F"], planned: "F" },
  }));
  assert.equal(toast.planned, "F");
  assert.deepEqual(toast.destinations, ["E", "F"]);
  assert.equal(toast.durationMs, TOAST_MS.linked);

  // nothing planned, or a planned name that isn't offered: no pre-selection
  const none = toastFor(notificationFor({ result: { name: "x", hash: "a", destinations: ["E"], planned: "" } }));
  assert.equal(none.planned, "");
  assert.equal(none.durationMs, TOAST_MS.linked);
  const stale = toastFor(notificationFor({ result: { name: "x", hash: "a", destinations: ["E"], planned: "Gone" } }));
  assert.equal(stale.planned, "");
});

test("buildPlanRequest puts a plan, or deletes it for no copy", () => {
  const settings = { stashUrl: "http://pc:9999/", apiKey: "k" };
  const put = buildPlanRequest(settings, { hash: "ab cd", destination: "E", name: "Show" });
  assert.equal(put.url, "http://pc:9999/falcon/api/torrents/ab%20cd/plan");
  assert.equal(put.init.method, "PUT");
  assert.equal(put.init.headers.ApiKey, "k");
  assert.deepEqual(JSON.parse(put.init.body), { destination: "E", name: "Show" });

  const del = buildPlanRequest(settings, { hash: "abc", destination: "" });
  assert.equal(del.init.method, "DELETE");
  assert.equal(del.init.body, undefined);
  assert.throws(() => buildPlanRequest(settings, { destination: "E" }));
});

test("planStatus says what the toast shows after a pick", () => {
  assert.deepEqual(planStatus("E", { plan: { destination: "E" }, copy: null }), {
    ok: true,
    text: "Will copy to E when done",
  });
  assert.equal(planStatus("E", { plan: null, copy: { status: "queued" } }).text, "Finished already: copying to E now");
  assert.deepEqual(planStatus("", null), { ok: true, text: "No copy" });
  const failed = planStatus("E", null, new Error("already copied to E (done)"));
  assert.equal(failed.ok, false);
  assert.match(failed.text, /already copied/);
});

test("only downloads that started in this session are sent", () => {
  const session = Date.parse("2026-11-25T10:00:00Z");
  const at = (iso, extra = {}) => ({ id: 1, filename: "x.torrent", startTime: iso, ...extra });

  // started after the browser or the extension started: sent
  assert.equal(startedThisSession(at("2026-11-25T10:00:01Z"), session), true);
  // the first event woke the worker a moment after the download began: still sent
  assert.equal(startedThisSession(at(new Date(session - SESSION_GRACE_MS + 500).toISOString()), session), true);

  // an old download Edge re-reports (history, a restored session): ignored
  assert.equal(startedThisSession(at("2026-11-24T23:51:00Z", { state: "complete" }), session), false);
  // a download from before a browser restart that Edge resumes: ignored
  assert.equal(startedThisSession(at("2026-11-25T09:40:00Z", { state: "in_progress" }), session), false);
  // the extension reloaded mid-download (the session starts again at the reload)
  const reload = Date.parse("2026-11-25T10:30:00Z");
  const running = at("2026-11-25T10:29:00Z", { state: "in_progress" });
  assert.equal(startedThisSession(running, session), true);
  assert.equal(startedThisSession(running, reload), false);

  // no start time, or no session yet: never sent
  assert.equal(startedThisSession({ id: 2 }, session), false);
  assert.equal(startedThisSession(at("not a date"), session), false);
  assert.equal(startedThisSession(at("2026-11-25T10:00:01Z"), undefined), false);
});
