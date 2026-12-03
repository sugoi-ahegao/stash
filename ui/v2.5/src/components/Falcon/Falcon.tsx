// fork: Falcon, the /falcon page. Torrents on the Pi's qBittorrent: downloading ones
// with an optional planned copy (started by the server when they finish), finished ones
// with a choice of whether to copy them and where. Nothing else copies on its own: a copy
// is an SFTP copy on Falcon's runner (a few at once, the rest queued) into the
// destination's staging folder, then a move into its final
// folder and a scan. Server: internal/falcon; contract: falcon/README.md.
import React, { useCallback, useEffect, useRef, useState } from "react";
import { Button, Form, ProgressBar } from "react-bootstrap";
import { Helmet } from "react-helmet";
import { useIntl } from "react-intl";
import { useLocation } from "react-router-dom";
import {
  faChevronDown,
  faChevronRight,
  faCheck,
  faCopy,
  faFileImport,
  faPause,
  faPlay,
  faRotate,
  faRotateRight,
  faTrash,
  faXmark,
} from "@fortawesome/free-solid-svg-icons";
import { useTitleProps } from "src/hooks/title";
import TextUtils from "src/utils/text";
import { Icon } from "src/components/Shared/Icon";
import { faFalcon } from "./falconIcon";
import { LoadingIndicator } from "src/components/Shared/LoadingIndicator";
import {
  FalconAPI,
  ICopy,
  IReport,
  ISettings,
  ITorrent,
  ITorrentList,
} from "./api";
import { FalconSettings } from "./FalconSettings";

const ACTIVE_REFRESH_MS = 3000;
// while anything downloads or is planned; the server itself polls every pollSeconds
const PENDING_REFRESH_MS = 5000;
const IDLE_REFRESH_MS = 30000;

function humanSize(bytes: number) {
  const { size, unit } = TextUtils.fileSize(bytes);
  const digits = TextUtils.fileSizeFractionalDigits(unit);
  return `${size.toFixed(digits)} ${TextUtils.formatFileSizeUnit(unit)}`;
}

// running on Falcon's runner: copying, or verifying or checking what it copied
const isRunning = (c: ICopy | null) =>
  !!c &&
  (c.active ||
    c.status === "copying" ||
    c.status === "verifying" ||
    c.status === "checking");

// running or waiting its turn: the page refreshes faster
const isActive = (c: ICopy | null) => isRunning(c) || c?.status === "queued";

// a rough time left, from bytes left and the current speed
function timeLeft(bytesLeft: number, speed: number) {
  const s = bytesLeft / speed;
  if (s < 60) return "<1 min left";
  const min = Math.round(s / 60);
  if (min < 60) return `~${min} min left`;
  const h = Math.floor(min / 60);
  const m = min % 60;
  return m ? `~${h} h ${m} min left` : `~${h} h left`;
}

const statusLabel: Record<ICopy["status"], string> = {
  queued: "queued",
  copying: "copying",
  verifying: "Verifying…",
  checking: "Checking video…",
  paused: "paused",
  failed: "failed",
  verify_failed: "verify failed",
  check_failed: "video check failed",
  done: "done",
};

const statusVariant: Record<ICopy["status"], string> = {
  queued: "text-info",
  copying: "text-info",
  verifying: "text-info",
  checking: "text-info",
  paused: "text-warning",
  failed: "text-danger",
  verify_failed: "text-danger",
  check_failed: "text-danger",
  done: "text-success",
};

const CopyState: React.FC<{ copy: ICopy | null }> = ({ copy }) => {
  if (!copy) return <span className="text-muted">not copied</span>;
  return (
    <>
      <span className={statusVariant[copy.status]}>
        {statusLabel[copy.status]} to {copy.destination}
      </span>
      {copy.status === "done" && copy.verified && (
        <span className="text-success falcon-verified">
          <Icon icon={faCheck} /> verified
        </span>
      )}
      {copy.status === "done" && copy.videoCheck && (
        <span className="text-muted falcon-video-check">
          video check: {copy.videoCheck}
        </span>
      )}
    </>
  );
};

const showsError = (c: ICopy | null) =>
  c?.status === "failed" ||
  c?.status === "verify_failed" ||
  c?.status === "check_failed";

const seconds = (s: number) => `${Math.round(s)}s`;

// check_failed: what the video check recorded, failing videos only
const CheckReport: React.FC<{ hash: string }> = ({ hash }) => {
  const [report, setReport] = useState<IReport>();
  const [error, setError] = useState("");

  useEffect(() => {
    let cancelled = false;
    FalconAPI.report(hash)
      .then((r) => !cancelled && setReport(r))
      .catch((e: Error) => !cancelled && setError(e.message));
    return () => {
      cancelled = true;
    };
  }, [hash]);

  if (error) return <div className="text-danger falcon-error">{error}</div>;
  if (!report) return <div className="text-muted falcon-report">Loading…</div>;

  const failing = (report.videos ?? []).filter((v) => v.status !== "ok");
  if (!failing.length) {
    return (
      <div className="text-muted falcon-report">
        No failing videos recorded.
      </div>
    );
  }

  return (
    <div className="falcon-report">
      {failing.map((v) => (
        <div key={v.file} className="falcon-report-video">
          <div className="falcon-report-file">{v.file}</div>
          <div className="falcon-torrent-meta">
            <span className="text-danger">{v.status}</span>
            {v.mode && <span>{v.mode} check</span>}
            {v.errors > 0 && (
              <span>
                {v.errors} error{v.errors === 1 ? "" : "s"}
              </span>
            )}
            {v.status === "truncated" && (
              <span>
                decoded {seconds(v.decoded)} of {seconds(v.expected)}
              </span>
            )}
          </div>
          {!!v.lines?.length && (
            <pre className="falcon-report-lines">{v.lines.join("\n")}</pre>
          )}
        </div>
      ))}
    </div>
  );
};

const isDownloading = (t: ITorrent) => !t.finished;

const DownloadProgress: React.FC<{ torrent: ITorrent }> = ({ torrent }) => {
  const pct = Math.max(0, Math.min(1, torrent.progress || 0)) * 100;
  return (
    <div className="falcon-download">
      <ProgressBar now={pct} variant="info" className="falcon-download-bar" />
      <span className="falcon-download-pct">
        {pct.toFixed(pct < 10 ? 1 : 0)}%
      </span>
    </div>
  );
};

// the planned copy of a torrent that hasn't finished: a select that sets it ("No copy"
// clears it), what it will do, and Clear (or Dismiss, for a plan the server cleared).
// The default destination arrives as a plan with source "default".
const PlanControls: React.FC<{
  torrent: ITorrent;
  destinations: string[];
  busy: boolean;
  run: (action: () => Promise<unknown>) => void;
}> = ({ torrent, destinations, busy, run }) => {
  const { plan, hash, name } = torrent;
  const planned = plan?.destination ?? "";
  const options =
    planned && !destinations.includes(planned)
      ? [planned, ...destinations]
      : destinations;

  function change(value: string) {
    if (value === planned) return;
    run(() =>
      value ? FalconAPI.setPlan(hash, value, name) : FalconAPI.clearPlan(hash)
    );
  }

  return (
    <div className="falcon-plan">
      {plan && !planned && plan.note && (
        <div className="text-warning falcon-plan-note">{plan.note}</div>
      )}
      {planned && (
        <div className="text-info falcon-plan-text">
          Will copy to {planned} when done
          {plan?.source === "default" && (
            <span className="text-muted"> (the default)</span>
          )}
        </div>
      )}
      <div className="falcon-actions">
        <Form.Control
          as="select"
          size="sm"
          className="input-control falcon-destination-select"
          value={planned}
          disabled={busy || (!options.length && !plan)}
          onChange={(e) => change(e.currentTarget.value)}
        >
          <option value="">No copy</option>
          {options.map((d) => (
            <option key={d} value={d}>
              {d}
            </option>
          ))}
        </Form.Control>
        {plan && plan.source !== "none" && (
          <Button
            size="sm"
            variant="secondary"
            disabled={busy}
            onClick={() => run(() => FalconAPI.clearPlan(hash))}
          >
            <Icon icon={faXmark} /> {planned ? "Clear" : "Dismiss"}
          </Button>
        )}
      </div>
    </div>
  );
};

const TorrentRow: React.FC<{
  torrent: ITorrent;
  destinations: string[];
  // the one the page was opened at: scrolled to and highlighted
  focused: boolean;
  onChanged: () => void;
}> = ({ torrent, destinations, focused, onChanged }) => {
  const intl = useIntl();
  const row = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (focused) row.current?.scrollIntoView({ block: "center" });
  }, [focused]);
  const { copy } = torrent;
  const [destination, setDestination] = useState(
    copy?.destination ?? destinations[0] ?? ""
  );
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [showReport, setShowReport] = useState(false);

  useEffect(() => {
    if (copy?.status !== "check_failed") setShowReport(false);
  }, [copy?.status]);

  useEffect(() => {
    if (!destinations.includes(destination) && destinations.length) {
      setDestination(destinations[0]);
    }
  }, [destinations, destination]);

  async function run(action: () => Promise<unknown>) {
    setBusy(true);
    setError("");
    try {
      await action();
      onChanged();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  function forget() {
    if (
      !window.confirm(
        `Forget the copy of "${torrent.name}"? Files already copied stay where they are.`
      )
    )
      return;
    run(() => FalconAPI.forget(torrent.hash));
  }

  function discard() {
    if (
      !window.confirm(
        `Delete the staged copy of "${torrent.name}"? Its files in staging are deleted and the copy is forgotten.`
      )
    )
      return;
    run(() => FalconAPI.discard(torrent.hash));
  }

  function moveAnyway() {
    if (
      !window.confirm(
        "The video didn't decode cleanly. Move it into the library anyway?"
      )
    )
      return;
    run(() => FalconAPI.moveAnyway(torrent.hash));
  }

  const forgetButton = (
    <Button size="sm" variant="secondary" disabled={busy} onClick={forget}>
      <Icon icon={faXmark} /> Forget
    </Button>
  );

  const discardButton = (
    <Button size="sm" variant="danger" disabled={busy} onClick={discard}>
      <Icon icon={faTrash} /> Delete staged copy
    </Button>
  );

  const pauseButton = (
    <Button
      size="sm"
      variant="secondary"
      disabled={busy}
      onClick={() => run(() => FalconAPI.pause(torrent.hash))}
    >
      <Icon icon={faPause} /> Pause
    </Button>
  );

  function renderActions() {
    if (isDownloading(torrent)) {
      return (
        <PlanControls
          torrent={torrent}
          destinations={destinations}
          busy={busy}
          run={run}
        />
      );
    }

    const status = copy?.status;

    // waiting its turn on Falcon's runner; Pause takes it out of the queue
    if (status === "queued") {
      return (
        <div className="falcon-actions">
          <span className="text-info">
            Queued{copy!.position > 0 && ` (#${copy!.position})`}
          </span>
          {pauseButton}
        </div>
      );
    }

    if (status === "copying") {
      const total = copy!.bytesTotal || torrent.size;
      const pct = total ? (copy!.bytesDone / total) * 100 : 0;
      const speed = copy!.speed || 0;
      const left = Math.max(0, total - copy!.bytesDone);
      return (
        <div className="falcon-progress">
          <ProgressBar now={pct} label={`${pct.toFixed(0)}%`} />
          <div className="falcon-progress-line">
            <span className="text-muted falcon-progress-stats">
              <span>
                {humanSize(copy!.bytesDone)} of {humanSize(total)}
              </span>
              {speed > 0 && <span>{humanSize(speed)}/s</span>}
              {speed > 0 && <span>{timeLeft(left, speed)}</span>}
            </span>
            {pauseButton}
          </div>
        </div>
      );
    }

    // after the copy: verifying, then the video check; info-coloured and striped,
    // unlike the copy bar
    if (status === "verifying" || status === "checking") {
      const pct = Math.max(0, Math.min(1, copy!.phaseProgress || 0)) * 100;
      return (
        <div className="falcon-progress">
          <ProgressBar
            now={pct}
            variant="info"
            striped
            animated
            label={`${pct.toFixed(0)}%`}
          />
          <div className="falcon-progress-line">
            <span className="text-info">
              {statusLabel[status]} {pct.toFixed(0)}%
            </span>
            {pauseButton}
          </div>
        </div>
      );
    }

    if (status === "verify_failed") {
      return (
        <div className="falcon-actions">
          <Button
            size="sm"
            variant="primary"
            disabled={busy}
            onClick={() => run(() => FalconAPI.copy(torrent.hash))}
          >
            <Icon icon={faRotateRight} /> Retry
          </Button>
          {forgetButton}
        </div>
      );
    }

    if (status === "check_failed") {
      return (
        <div className="falcon-actions">
          <Button
            size="sm"
            variant="secondary"
            onClick={() => setShowReport(!showReport)}
          >
            <Icon icon={showReport ? faChevronDown : faChevronRight} /> Details
          </Button>
          <Button
            size="sm"
            variant="primary"
            disabled={busy}
            onClick={moveAnyway}
          >
            <Icon icon={faFileImport} /> Move anyway
          </Button>
          {discardButton}
        </div>
      );
    }

    if (status === "paused" || status === "failed") {
      return (
        <div className="falcon-actions">
          {copy!.bytesTotal > 0 && (
            <span className="text-muted">
              {humanSize(copy!.bytesDone)} of {humanSize(copy!.bytesTotal)}
            </span>
          )}
          <Button
            size="sm"
            variant="primary"
            disabled={busy}
            onClick={() => run(() => FalconAPI.copy(torrent.hash))}
          >
            <Icon icon={faPlay} /> Resume
          </Button>
          {discardButton}
          {forgetButton}
        </div>
      );
    }

    if (status === "done") {
      return (
        <div className="falcon-actions">
          <span className="falcon-final-path" title={copy!.finalPath}>
            {copy!.finalPath}
          </span>
          {forgetButton}
        </div>
      );
    }

    if (!destinations.length) return null;

    return (
      <div className="falcon-actions">
        <Form.Control
          as="select"
          size="sm"
          className="input-control falcon-destination-select"
          value={destination}
          onChange={(e) => setDestination(e.currentTarget.value)}
        >
          {destinations.map((d) => (
            <option key={d} value={d}>
              {d}
            </option>
          ))}
        </Form.Control>
        <Button
          size="sm"
          variant="primary"
          disabled={busy || !destination}
          onClick={() => run(() => FalconAPI.copy(torrent.hash, destination))}
        >
          <Icon icon={faCopy} /> Copy
        </Button>
      </div>
    );
  }

  return (
    <div ref={row} className={`falcon-torrent${focused ? " focused" : ""}`}>
      <div className="falcon-torrent-info">
        <div className="falcon-torrent-name" title={torrent.contentPath}>
          {torrent.name}
        </div>
        {isDownloading(torrent) ? (
          <div className="falcon-torrent-meta">
            {torrent.state === "waiting" ? (
              <span>waiting for qBittorrent</span>
            ) : (
              <>
                {torrent.size > 0 && <span>{humanSize(torrent.size)}</span>}
                {torrent.addedOn && (
                  <span>
                    added {TextUtils.formatDateTime(intl, torrent.addedOn)}
                  </span>
                )}
                {torrent.state && <span>qBittorrent: {torrent.state}</span>}
              </>
            )}
          </div>
        ) : (
          <div className="falcon-torrent-meta">
            <span>{humanSize(torrent.size)}</span>
            {torrent.completedOn && (
              <span>
                finished {TextUtils.formatDateTime(intl, torrent.completedOn)}
              </span>
            )}
            {torrent.state && <span>qBittorrent: {torrent.state}</span>}
            <CopyState copy={copy} />
          </div>
        )}
        {isDownloading(torrent) && torrent.state !== "waiting" && (
          <DownloadProgress torrent={torrent} />
        )}
        {showsError(copy) && copy!.error && (
          <div className="text-danger falcon-error">{copy!.error}</div>
        )}
        {error && <div className="text-danger falcon-error">{error}</div>}
      </div>
      <div className="falcon-torrent-actions">{renderActions()}</div>
      {showReport && copy?.status === "check_failed" && (
        <CheckReport hash={torrent.hash} />
      )}
    </div>
  );
};

export const Falcon: React.FC = () => {
  const intl = useIntl();
  const [list, setList] = useState<ITorrentList>();
  const [settings, setSettings] = useState<ISettings>();
  const [loadError, setLoadError] = useState("");
  const [polling, setPolling] = useState(false);
  const [showSettings, setShowSettings] = useState(false);

  // /falcon?hash=…, as the extension's toasts link here
  const { search } = useLocation();
  const focusHash = new URLSearchParams(search).get("hash")?.toLowerCase();
  const lookedFor = useRef<string>();

  const loadTorrents = useCallback(async () => {
    try {
      setList(await FalconAPI.torrents());
      setLoadError("");
    } catch (e) {
      setLoadError((e as Error).message);
    }
  }, []);

  const loadSettings = useCallback(async () => {
    try {
      const s = await FalconAPI.settings();
      setSettings(s);
      // open settings straight away until there's something to copy with
      if (!s.qbitUrl || !s.destinations.length) setShowSettings(true);
    } catch (e) {
      setLoadError((e as Error).message);
    }
  }, []);

  useEffect(() => {
    loadTorrents();
    loadSettings();
  }, [loadTorrents, loadSettings]);

  const anyActive =
    !!list?.active ||
    !!list?.queued ||
    !!list?.torrents.some((t) => isActive(t.copy));
  const anyPending = !!list?.torrents.some((t) => isDownloading(t) || t.plan);
  const refreshMs = anyActive
    ? ACTIVE_REFRESH_MS
    : anyPending
      ? PENDING_REFRESH_MS
      : IDLE_REFRESH_MS;

  useEffect(() => {
    const id = window.setInterval(loadTorrents, refreshMs);
    return () => window.clearInterval(id);
  }, [refreshMs, loadTorrents]);

  async function pollNow() {
    setPolling(true);
    try {
      setList(await FalconAPI.poll());
      setLoadError("");
    } catch (e) {
      setLoadError((e as Error).message);
    } finally {
      setPolling(false);
    }
  }

  const found = !!list?.torrents.some(
    (t) => t.hash.toLowerCase() === focusHash
  );

  // one just added isn't listed until the next poll
  useEffect(() => {
    if (!list || !focusHash || found || lookedFor.current === focusHash) return;
    lookedFor.current = focusHash;
    FalconAPI.poll()
      .then(setList)
      .catch((e) => setLoadError((e as Error).message));
  }, [list, focusHash, found]);

  if (!list && !settings && !loadError) return <LoadingIndicator />;

  const destinations = settings?.destinations.map((d) => d.name) ?? [];
  const downloading = list?.torrents.filter(isDownloading) ?? [];
  const finished = list?.torrents.filter((t) => !isDownloading(t)) ?? [];

  function renderGroup(title: string, torrents: ITorrent[]) {
    if (!torrents.length) return null;
    return (
      <>
        <h6 className="falcon-group-heading">{title}</h6>
        <div className="falcon-torrents">
          {torrents.map((t) => (
            <TorrentRow
              key={t.hash}
              torrent={t}
              destinations={destinations}
              focused={t.hash.toLowerCase() === focusHash}
              onChanged={loadTorrents}
            />
          ))}
        </div>
      </>
    );
  }

  const copying = list?.active ?? 0;
  const queued = list?.queued ?? 0;
  const counts = [
    copying > 0 && `${copying} copying`,
    queued > 0 && `${queued} queued`,
  ]
    .filter(Boolean)
    .join(", ");

  const notConfigured =
    settings && (!settings.qbitUrl || !settings.destinations.length);

  return (
    <div className="falcon">
      <div className="falcon-header">
        <div className="falcon-title">
          <h2>
            <Icon icon={faFalcon} className="falcon-logo" /> Falcon
          </h2>
          {counts && <span className="text-muted falcon-counts">{counts}</span>}
        </div>
        <Button
          variant="secondary"
          size="sm"
          disabled={polling}
          onClick={pollNow}
        >
          <Icon icon={faRotate} spin={polling} /> Poll now
        </Button>
      </div>

      <div className="falcon-status">
        <span className="text-muted">
          Last polled:{" "}
          {list?.polledAt
            ? TextUtils.formatDateTime(intl, list.polledAt)
            : "not yet"}
        </span>
        {list?.pollError && (
          <div className="text-danger">Poll failed: {list.pollError}</div>
        )}
        {loadError && <div className="text-danger">{loadError}</div>}
      </div>

      {notConfigured && (
        <div className="alert alert-warning falcon-setup">
          {!settings.qbitUrl && "qBittorrent isn't set up yet. "}
          {!settings.destinations.length && "There are no destinations yet. "}
          Fill them in under{" "}
          <Button
            variant="link"
            className="p-0 align-baseline"
            onClick={() => setShowSettings(true)}
          >
            Settings
          </Button>
          .
        </div>
      )}

      {list &&
        (list.torrents.length ? (
          <>
            {renderGroup("Downloading", downloading)}
            {renderGroup("Finished", finished)}
          </>
        ) : (
          <div className="falcon-empty text-muted">No torrents on the Pi.</div>
        ))}

      <div className="falcon-settings-section">
        <Button
          variant="link"
          className="falcon-settings-toggle"
          onClick={() => setShowSettings(!showSettings)}
        >
          <Icon icon={showSettings ? faChevronDown : faChevronRight} /> Settings
        </Button>
        {showSettings && settings && (
          <FalconSettings settings={settings} onSaved={loadSettings} />
        )}
      </div>
    </div>
  );
};

const FalconPage: React.FC = () => {
  const titleProps = useTitleProps("Falcon");
  return (
    <>
      <Helmet {...titleProps} />
      <Falcon />
    </>
  );
};

export default FalconPage;
