// fork: Falcon settings, shown on /falcon. Passwords are write-only: the server never
// returns them, and a blank one on save keeps the stored one.
import React, { useEffect, useState } from "react";
import { Badge, Button, Col, Form, Row } from "react-bootstrap";
import { faPlus, faTrash } from "@fortawesome/free-solid-svg-icons";
import { Icon } from "src/components/Shared/Icon";
import {
  FalconAPI,
  IDestination,
  IGenerate,
  ISettings,
  ITestResult,
  VideoCheck,
} from "./api";

interface IProps {
  settings: ISettings;
  onSaved: () => void;
}

const allGenerate: IGenerate = {
  covers: true,
  phashes: true,
  previews: true,
  sprites: true,
};

const generateOptions: [keyof IGenerate, string][] = [
  ["covers", "Covers"],
  ["phashes", "Phashes"],
  ["previews", "Previews"],
  ["sprites", "Sprites"],
];

const emptyDestination: IDestination = { name: "", staging: "", final: "" };

// the server fills it in with the day each torrent was added (destination.go)
const datePlaceholder = "<date>";

function today() {
  const now = new Date();
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(
    now.getDate()
  )}`;
}

// What to say under a final folder: the placeholder's preview as it's typed, and
// the server's warnings about the saved folders.
const FinalHelp: React.FC<{ destination: IDestination }> = ({
  destination: { final, inLibrary, crossVolume },
}) => (
  <>
    <span className="d-block">
      <code>{datePlaceholder}</code> becomes the day the torrent was added
      (YYYY-MM-DD).
    </span>
    {final.includes(datePlaceholder) && (
      <span className="d-block falcon-path-preview">
        Added today:{" "}
        <code>{final.trim().split(datePlaceholder).join(today())}</code>
      </span>
    )}
    {inLibrary === false && (
      <Badge variant="warning">
        Not inside a Stash library: the scan won&apos;t import it
      </Badge>
    )}
    {crossVolume && (
      <Badge variant="warning">
        Staging and final are on different drives: the move will fail
      </Badge>
    )}
  </>
);

const TextField: React.FC<{
  label: string;
  value: string;
  onChange: (v: string) => void;
  placeholder?: string;
  type?: string;
  help?: React.ReactNode;
}> = ({ label, value, onChange, placeholder, type = "text", help }) => (
  <Form.Group>
    <Form.Label>{label}</Form.Label>
    <Form.Control
      className="text-input"
      type={type}
      value={value}
      placeholder={placeholder}
      autoComplete={type === "password" ? "new-password" : "off"}
      onChange={(e) => onChange(e.currentTarget.value)}
    />
    {help && <Form.Text className="text-muted">{help}</Form.Text>}
  </Form.Group>
);

const TestLine: React.FC<{ label: string; result: string }> = ({
  label,
  result,
}) => {
  const ok = result === "ok" || result.startsWith("ok:");
  return (
    <div className={ok ? "text-success" : "text-danger"}>
      {label}: {result}
    </div>
  );
};

export const FalconSettings: React.FC<IProps> = ({ settings, onSaved }) => {
  const [draft, setDraft] = useState<ISettings>(settings);
  const [saving, setSaving] = useState(false);
  const [testing, setTesting] = useState(false);
  const [error, setError] = useState("");
  const [saved, setSaved] = useState(false);
  const [testResult, setTestResult] = useState<ITestResult>();

  useEffect(() => {
    setDraft({ ...settings, qbitPassword: "", sshPassword: "" });
  }, [settings]);

  function set<K extends keyof ISettings>(key: K, value: ISettings[K]) {
    setSaved(false);
    setDraft((d) => ({ ...d, [key]: value }));
  }

  function setDestination(i: number, patch: Partial<IDestination>) {
    setSaved(false);
    setDraft((d) => {
      const old = d.destinations[i];
      // renaming the default keeps it the default
      const renamedDefault =
        patch.name !== undefined &&
        old.name !== "" &&
        old.name === d.defaultDestination;
      return {
        ...d,
        destinations: d.destinations.map((x, j) =>
          j === i ? { ...x, ...patch } : x
        ),
        defaultDestination: renamedDefault
          ? (patch.name ?? "")
          : d.defaultDestination,
      };
    });
  }

  function removeDestination(i: number) {
    setSaved(false);
    setDraft((d) => ({
      ...d,
      destinations: d.destinations.filter((_, j) => j !== i),
      defaultDestination:
        d.destinations[i].name === d.defaultDestination
          ? ""
          : d.defaultDestination,
    }));
  }

  async function save(body: ISettings) {
    setSaving(true);
    setError("");
    try {
      await FalconAPI.saveSettings(body);
      setSaved(true);
      onSaved();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setSaving(false);
    }
  }

  function onSave(e: React.FormEvent) {
    e.preventDefault();
    save({
      ...draft,
      defaultDestination: (draft.defaultDestination ?? "").trim(),
      destinations: draft.destinations.map(({ name, staging, final }) => ({
        name: name.trim(),
        staging: staging.trim(),
        final: final.trim(),
      })),
    });
  }

  // Forgets the pinned key only; sends the saved settings, not unsaved edits.
  function resetHostKey() {
    if (
      !window.confirm(
        "Forget the Pi's SSH host key? The next connection pins whatever key it sees."
      )
    )
      return;
    save({
      ...settings,
      qbitPassword: "",
      sshPassword: "",
      sshHostKey: "",
      resetHostKey: true,
    });
  }

  async function test() {
    setTesting(true);
    setError("");
    setTestResult(undefined);
    try {
      setTestResult(await FalconAPI.test());
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setTesting(false);
    }
  }

  const passwordPlaceholder = (isSet?: boolean) =>
    isSet ? "set (leave blank to keep)" : "not set";

  return (
    <Form className="falcon-settings" onSubmit={onSave}>
      <h5>qBittorrent</h5>
      <Row>
        <Col md={6}>
          <TextField
            label="Web UI URL"
            value={draft.qbitUrl}
            placeholder="http://raspberrypi:8080"
            onChange={(v) => set("qbitUrl", v)}
          />
        </Col>
        <Col md={3} sm={6}>
          <TextField
            label="Username"
            value={draft.qbitUsername}
            onChange={(v) => set("qbitUsername", v)}
          />
        </Col>
        <Col md={3} sm={6}>
          <TextField
            label="Password"
            type="password"
            value={draft.qbitPassword}
            placeholder={passwordPlaceholder(settings.qbitPasswordSet)}
            onChange={(v) => set("qbitPassword", v)}
          />
        </Col>
      </Row>
      <Row>
        <Col md={6}>
          <TextField
            label="Save path on the Pi"
            value={draft.savePathBase}
            placeholder="/media/pranav/Segate/torrents"
            help="New torrents go into a dated folder under this."
            onChange={(v) => set("savePathBase", v)}
          />
        </Col>
        <Col md={3} sm={6}>
          <Form.Group>
            <Form.Label>Poll every (seconds)</Form.Label>
            <Form.Control
              className="text-input"
              type="number"
              min={5}
              value={draft.pollSeconds}
              onChange={(e) =>
                set("pollSeconds", Number(e.currentTarget.value) || 0)
              }
            />
          </Form.Group>
        </Col>
        <Col md={3} sm={6} className="d-flex align-items-center">
          <Form.Check
            id="falcon-start-stopped"
            label="Add torrents stopped"
            checked={draft.startStopped}
            onChange={(e) => set("startStopped", e.currentTarget.checked)}
          />
        </Col>
      </Row>
      <Row>
        <Col md={6}>
          <Form.Group>
            <Form.Label>Video check</Form.Label>
            <Form.Control
              as="select"
              className="input-control"
              value={draft.videoCheck || "off"}
              onChange={(e) =>
                set("videoCheck", e.currentTarget.value as VideoCheck)
              }
            >
              <option value="off">Off</option>
              <option value="quick">Quick (keyframes only)</option>
              <option value="full">Full (decode everything)</option>
            </Form.Control>
            <Form.Text className="text-muted">
              After a copy is verified, Stash&apos;s ffmpeg decodes each video
              to catch damage. Full is thorough; Quick is much faster.
            </Form.Text>
          </Form.Group>
        </Col>
        <Col md={6}>
          <Form.Group>
            <Form.Label>Copies at once</Form.Label>
            <Form.Control
              className="text-input"
              type="number"
              min={1}
              max={6}
              value={draft.copyParallel || 2}
              onChange={(e) =>
                set(
                  "copyParallel",
                  Math.min(6, Math.max(1, Number(e.currentTarget.value) || 1))
                )
              }
            />
            <Form.Text className="text-muted">
              How many copies run at the same time. The rest wait in
              Falcon&apos;s queue.
            </Form.Text>
          </Form.Group>
        </Col>
      </Row>
      <Row>
        <Col md={6}>
          <Form.Group>
            <Form.Label>Copy speed limit (MB/s)</Form.Label>
            <Form.Control
              className="text-input"
              type="number"
              min={0}
              step={0.5}
              value={draft.copySpeedLimit || ""}
              placeholder="unlimited"
              onChange={(e) =>
                set(
                  "copySpeedLimit",
                  Math.max(0, Number(e.currentTarget.value) || 0)
                )
              }
            />
            <Form.Text className="text-muted">
              The most all copies together take from the Pi. Empty or 0 is
              unlimited. Fewer copies at once also eases the Pi&apos;s disk.
            </Form.Text>
          </Form.Group>
        </Col>
      </Row>

      <h5>SSH to the Pi</h5>
      <Row>
        <Col md={6}>
          <TextField
            label="Host"
            value={draft.sshHost}
            placeholder="raspberrypi"
            onChange={(v) => set("sshHost", v)}
          />
        </Col>
        <Col md={2} sm={4}>
          <Form.Group>
            <Form.Label>Port</Form.Label>
            <Form.Control
              className="text-input"
              type="number"
              value={draft.sshPort}
              onChange={(e) =>
                set("sshPort", Number(e.currentTarget.value) || 0)
              }
            />
          </Form.Group>
        </Col>
        <Col md={4} sm={8}>
          <TextField
            label="User"
            value={draft.sshUser}
            onChange={(v) => set("sshUser", v)}
          />
        </Col>
      </Row>
      <Row>
        <Col md={6}>
          <TextField
            label="Password"
            type="password"
            value={draft.sshPassword}
            placeholder={passwordPlaceholder(settings.sshPasswordSet)}
            onChange={(v) => set("sshPassword", v)}
          />
        </Col>
        <Col md={6}>
          <TextField
            label="Private key file (on this PC)"
            value={draft.sshKeyPath}
            help="Used instead of the password when set."
            onChange={(v) => set("sshKeyPath", v)}
          />
        </Col>
      </Row>
      <Form.Group>
        <Form.Label>Host key</Form.Label>
        {settings.sshHostKey ? (
          <div className="falcon-host-key">
            <code>{settings.sshHostKey}</code>
            <Button
              size="sm"
              variant="secondary"
              disabled={saving}
              onClick={resetHostKey}
            >
              Reset host key
            </Button>
          </div>
        ) : (
          <div className="text-muted">
            Not pinned yet: the first connection pins it.
          </div>
        )}
      </Form.Group>

      <h5>Generate for new videos</h5>
      <p className="text-muted">
        What Stash&apos;s scan makes for the videos of each imported torrent,
        and only for those, whatever the Tasks page&apos;s scan options say.
      </p>
      <Form.Group className="falcon-generate">
        {generateOptions.map(([key, label]) => (
          <Form.Check
            inline
            key={key}
            id={`falcon-generate-${key}`}
            label={label}
            checked={(draft.generate ?? allGenerate)[key]}
            onChange={(e) =>
              set("generate", {
                ...(draft.generate ?? allGenerate),
                [key]: e.target.checked,
              })
            }
          />
        ))}
      </Form.Group>

      <Form.Group className="falcon-identify">
        <Form.Check
          id="falcon-identify"
          label="Identify new videos (StashDB)"
          checked={draft.identify ?? true}
          onChange={(e) => set("identify", e.target.checked)}
        />
        <Form.Text className="text-muted">
          After each import&apos;s scan, Stash&apos;s Identify runs on just the
          scenes it made, with the Identify dialog&apos;s saved defaults (Tasks
          › Identify › Set as default, no need to run it), else every stash-box
          with the dialog&apos;s default options.
        </Form.Text>
      </Form.Group>

      <h5>Destinations</h5>
      <p className="text-muted">
        Copies go to the staging folder, then move to the final folder, which
        Stash then scans. Both folders must be on the same drive. The default is
        pre-selected for every torrent that hasn&apos;t finished; pick another,
        or No copy, on the page or in the extension&apos;s toast.
      </p>
      {draft.destinations.map((d, i) => (
        <div className="falcon-destination" key={i}>
          <Row>
            <Col md={3}>
              <TextField
                label="Name"
                value={d.name}
                placeholder="E drive"
                onChange={(v) => setDestination(i, { name: v })}
              />
            </Col>
            <Col md={4}>
              <TextField
                label="Staging folder"
                value={d.staging}
                onChange={(v) => setDestination(i, { staging: v })}
              />
            </Col>
            <Col md={4}>
              <TextField
                label="Final folder"
                value={d.final}
                onChange={(v) => setDestination(i, { final: v })}
                help={<FinalHelp destination={d} />}
              />
              <Form.Check
                id={`falcon-default-${i}`}
                className="falcon-destination-default"
                label="Default for every torrent"
                checked={d.name !== "" && d.name === draft.defaultDestination}
                disabled={d.name.trim() === ""}
                onChange={(e) =>
                  set("defaultDestination", e.target.checked ? d.name : "")
                }
              />
            </Col>
            <Col md={1} className="falcon-destination-remove">
              <Button
                variant="danger"
                size="sm"
                title="Remove destination"
                onClick={() => removeDestination(i)}
              >
                <Icon icon={faTrash} />
              </Button>
            </Col>
          </Row>
        </div>
      ))}
      <Button
        variant="secondary"
        size="sm"
        onClick={() =>
          set("destinations", [...draft.destinations, emptyDestination])
        }
      >
        <Icon icon={faPlus} /> Add destination
      </Button>

      <div className="falcon-settings-actions">
        <Button type="submit" variant="primary" disabled={saving}>
          {saving ? "Saving…" : "Save"}
        </Button>
        <Button variant="secondary" disabled={testing} onClick={test}>
          {testing ? "Testing…" : "Test connection"}
        </Button>
        {saved && <span className="text-success">Saved.</span>}
        <span className="text-muted">Test uses the saved settings.</span>
      </div>
      {testResult && (
        <div className="falcon-test-result">
          <TestLine label="qBittorrent" result={testResult.qbit} />
          <TestLine label="SSH" result={testResult.ssh} />
        </div>
      )}
      {error && <div className="text-danger mt-2">{error}</div>}
    </Form>
  );
};
