// The panel's settings: whether downloads start, where Stash is, and the way to
// the tuning and test bench. The dev build adds made-up toasts.
import { cn } from "cn";
import { FlaskConicalIcon } from "lucide-react";
import { useState } from "react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";

import { fetchDefaults } from "../../stash.js";
import { formSettings, startView, testMessage } from "../view.js";

function StartSwitch({ start, onChange, onReset }) {
  return (
    <div className="flex items-start gap-3">
      <div className="grid flex-1 gap-1">
        <Label htmlFor="startNow" className="cursor-pointer">
          Start downloads right away
        </Label>
        <p className="text-xs text-muted-foreground">On: new torrents start downloading. Off: they're added paused.</p>
        <p className="text-xs text-muted-foreground empty:hidden">
          {start.note}
          {start.overridden && (
            <Button type="button" variant="link" className="h-auto p-0 text-xs" onClick={onReset}>
              Use Falcon's server setting
            </Button>
          )}
        </p>
      </div>
      <Switch id="startNow" checked={start.startNow} onCheckedChange={onChange} />
    </div>
  );
}

function ConnectionForm({ initial, onSave }) {
  const [form, setForm] = useState({ stashUrl: initial.stashUrl, apiKey: initial.apiKey });
  const [status, setStatus] = useState({ text: "" });
  const [testing, setTesting] = useState(false);

  async function save(event) {
    event.preventDefault();
    const values = formSettings(form);
    await onSave(values);
    setForm(values);
    setStatus({ text: "Saved.", kind: "ok" });
  }

  async function test() {
    setTesting(true);
    setStatus({ text: "Testing…" });
    try {
      setStatus({ text: testMessage(await fetchDefaults(formSettings(form))), kind: "ok" });
    } catch (error) {
      setStatus({ text: error.message, kind: "fail" });
    } finally {
      setTesting(false);
    }
  }

  const field = (key) => ({
    id: key,
    value: form[key],
    spellCheck: false,
    onChange: (event) => setForm({ ...form, [key]: event.target.value }),
  });

  return (
    <form className="grid gap-2.5" onSubmit={save}>
      <div className="grid gap-1">
        <Label htmlFor="stashUrl" className="text-xs text-muted-foreground">
          Stash URL
        </Label>
        <Input type="url" placeholder="http://localhost:9999" {...field("stashUrl")} />
      </div>
      <div className="grid gap-1">
        <Label htmlFor="apiKey" className="text-xs text-muted-foreground">
          API key
        </Label>
        <Input type="password" placeholder="none" autoComplete="off" {...field("apiKey")} />
      </div>
      <div className="grid grid-cols-2 gap-2">
        <Button type="submit" size="sm">
          Save
        </Button>
        <Button type="button" variant="outline" size="sm" disabled={testing} onClick={test}>
          Test
        </Button>
      </div>
      <p
        className={cn(
          "text-xs wrap-anywhere empty:hidden",
          status.kind === "ok" && "text-success",
          status.kind === "fail" && "text-destructive",
        )}
        aria-live="polite"
      >
        {status.text}
      </p>
    </form>
  );
}

const PREVIEWS = { ok: "Added", already: "Already there", error: "Error" };

// Dev build only: made-up toasts to look at.
function ToastLab({ onFold }) {
  const [folded, setFolded] = useState(false);
  function preview(kind) {
    if (folded) onFold();
    // folding first takes a moment to be seen
    setTimeout(() => chrome.runtime.sendMessage({ type: "falcon-preview", kind }), folded ? 500 : 0);
  }

  return (
    <div className="grid gap-2">
      <Label className="text-xs text-muted-foreground">Toasts (dev build only)</Label>
      <div className="grid grid-cols-3 gap-2">
        {Object.entries(PREVIEWS).map(([kind, name]) => (
          <Button key={kind} type="button" variant="outline" size="sm" onClick={() => preview(kind)}>
            {name}
          </Button>
        ))}
      </div>
      <div className="flex items-center justify-between gap-3">
        <Label htmlFor="previewFolded" className="cursor-pointer">
          Fold the panel before previewing
        </Label>
        <Switch id="previewFolded" checked={folded} onCheckedChange={setFolded} />
      </div>
    </div>
  );
}

export function Settings({ settings, override, serverDefault, defaultsError, onStart, onReset, onSave, onFold, onBench }) {
  return (
    <div className="flex flex-col gap-4">
      <StartSwitch start={startView(override, serverDefault)} onChange={onStart} onReset={onReset} />
      {defaultsError && <p className="text-xs wrap-anywhere text-destructive">{defaultsError}</p>}
      <ConnectionForm initial={settings} onSave={onSave} />
      {import.meta.env.MODE === "dev" && <ToastLab onFold={onFold} />}
      <Button
        type="button"
        variant="ghost"
        size="sm"
        className="justify-start px-0"
        onClick={onBench}
      >
        <FlaskConicalIcon />
        Tuning and test bench
      </Button>
    </div>
  );
}
