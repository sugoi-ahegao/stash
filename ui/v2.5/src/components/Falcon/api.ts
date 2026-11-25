// fork: Falcon. Fetch wrappers for the server's REST API at /falcon/api (contract:
// falcon/README.md). Auth is the session cookie; errors are {"error": "..."} on non-2xx.
import { getPlatformURL } from "src/core/createClient";

export type CopyStatus =
  | "queued"
  | "copying"
  | "verifying" // each staged file's size and SHA-256 against the Pi's
  | "checking" // the video check: Stash's ffmpeg decodes each staged video
  | "paused"
  | "failed"
  | "verify_failed" // error names the file; Resume (POST copy) is the Retry
  | "check_failed" // left in staging: move anyway or discard
  | "done";

export interface ICopy {
  hash: string;
  name: string;
  destination: string;
  status: CopyStatus;
  bytesDone: number;
  bytesTotal: number;
  error: string;
  verified?: boolean; // every file's size and SHA-256 matched the Pi's
  // the video check's outcome: "3 videos ok", "skipped: no videos", "off"; "" before it
  videoCheck?: string;
  phaseProgress?: number; // 0..1 of verifying or checking, while it runs
  active: boolean; // running now on Falcon's runner (copying, verifying or checking)
  position: number; // place in Falcon's queue while queued (1 = next), else 0
  speed: number; // bytes a second while copying
  finalPath: string;
  updatedAt: string;
}

export interface ITorrent {
  hash: string;
  name: string;
  size: number;
  contentPath: string;
  savePath: string;
  addedOn: string;
  completedOn: string; // zero time while unfinished
  // qBittorrent's, or "waiting" (a plan for a torrent qBittorrent doesn't list yet)
  // or "gone" (a copy whose torrent left qBittorrent)
  state: string;
  progress: number; // 0..1
  finished: boolean;
  copy: ICopy | null;
  plan: IPlan | null;
}

// destination "" means the server cleared the plan (note says why), or "No copy"
// was picked while a default is set (source "none")
export interface IPlan {
  destination: string;
  note: string;
  // picked: chosen by hand; default: the default destination; none: "No copy"
  source: "picked" | "default" | "none";
}

export interface IPlanResult {
  plan: IPlan | null;
  copy: ICopy | null; // set when the torrent had already finished
}

export interface ITorrentList {
  polledAt: string | null;
  active: number; // copies running now
  queued: number; // copies waiting in Falcon's queue
  pollError: string;
  torrents: ITorrent[];
}

export interface IDestination {
  name: string;
  staging: string;
  final: string;
  inLibrary?: boolean; // read-only
  crossVolume?: boolean; // read-only: staging and final are on different drives
}

export type VideoCheck = "off" | "quick" | "full";

export interface ISettings {
  qbitUrl: string;
  qbitUsername: string;
  qbitPassword: string; // write-only: "" keeps the stored one
  qbitPasswordSet?: boolean; // read-only
  savePathBase: string;
  startStopped: boolean;
  pollSeconds: number;
  videoCheck: VideoCheck;
  copyParallel: number; // copies run at once, 1–6
  copySpeedLimit: number; // total SFTP copy speed from the Pi, MB/s; 0 = unlimited
  sshHost: string;
  sshPort: number;
  sshUser: string;
  sshPassword: string; // write-only: "" keeps the stored one
  sshPasswordSet?: boolean; // read-only
  sshKeyPath: string;
  sshHostKey: string; // read-only
  resetHostKey?: boolean; // PUT only: forget the pinned host key
  destinations: IDestination[];
  // the destination every torrent is planned to unless one is picked; "" for none
  defaultDestination: string;
  // generated for the videos of each imported torrent; the server fills it on GET
  generate?: IGenerate;
  // run Stash's Identify on each import's new scenes; the server fills it on GET
  identify?: boolean;
}

export interface IGenerate {
  covers: boolean;
  phashes: boolean;
  previews: boolean;
  sprites: boolean;
}

export interface IReportFile {
  file: string;
  size: number;
  sha256: string;
}

export interface IReportVideo {
  file: string;
  mode: string;
  status: "ok" | "failed" | "truncated" | "errors";
  errors: number;
  lines: string[] | null; // the first ≤15 ffmpeg error lines
  decoded: number; // seconds
  expected: number; // seconds
  seconds: number; // how long the check took
}

export interface IReport {
  files: IReportFile[] | null;
  videos: IReportVideo[] | null;
}

export interface ITestResult {
  qbit: string;
  ssh: string;
}

export interface IAddRequest {
  magnet?: string;
  torrent?: string; // base64 .torrent bytes
  filename?: string;
  startStopped?: boolean;
}

export interface IAddResult {
  name: string;
  savePath: string;
  startStopped: boolean;
  hash: string; // "" if unreadable
  destinations: string[];
}

async function request<T>(
  method: string,
  path: string,
  body?: unknown
): Promise<T> {
  const init: RequestInit = { method };
  if (body !== undefined) {
    init.headers = { "Content-Type": "application/json" };
    init.body = JSON.stringify(body);
  }

  const res = await fetch(
    getPlatformURL(`falcon/api/${path}`).toString(),
    init
  );
  const text = await res.text();

  if (!res.ok) {
    let message = `${res.status} ${res.statusText}`;
    try {
      const parsed = JSON.parse(text);
      if (parsed?.error) message = parsed.error;
    } catch {
      if (text) message = text;
    }
    throw new Error(message);
  }

  return (text ? JSON.parse(text) : undefined) as T;
}

const hashPath = (hash: string) => `torrents/${encodeURIComponent(hash)}`;

export const FalconAPI = {
  defaults: () => request<{ startStopped: boolean }>("GET", "defaults"),
  add: (req: IAddRequest) => request<IAddResult>("POST", "add", req),
  torrents: () => request<ITorrentList>("GET", "torrents"),
  poll: () => request<ITorrentList>("POST", "poll"),
  // destination omitted: resume with the copy's existing destination
  copy: (hash: string, destination?: string) =>
    request<ICopy>(
      "POST",
      `${hashPath(hash)}/copy`,
      destination ? { destination } : {}
    ),
  setPlan: (hash: string, destination: string, name?: string) =>
    request<IPlanResult>("PUT", `${hashPath(hash)}/plan`, {
      destination,
      ...(name ? { name } : {}),
    }),
  clearPlan: (hash: string) =>
    request<void>("DELETE", `${hashPath(hash)}/plan`),
  pause: (hash: string) => request<ICopy>("POST", `${hashPath(hash)}/pause`),
  forget: (hash: string) => request<void>("DELETE", `${hashPath(hash)}/copy`),
  // check_failed only: move the staged copy into the library and scan it
  moveAnyway: (hash: string) =>
    request<ICopy>("POST", `${hashPath(hash)}/move-anyway`),
  // deletes the staged copy and forgets it (check_failed, paused or failed)
  discard: (hash: string) => request<void>("POST", `${hashPath(hash)}/discard`),
  report: (hash: string) => request<IReport>("GET", `${hashPath(hash)}/report`),
  settings: () => request<ISettings>("GET", "settings"),
  // the response body is not relied on: the page reloads settings after a save
  saveSettings: (s: ISettings) => request<unknown>("PUT", "settings", s),
  test: () => request<ITestResult>("POST", "test"),
};
