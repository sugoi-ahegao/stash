// The floating search panel: a search box and what the library has. Everything
// else is behind the gear. It runs in a frame that ../panel.js puts in the page.
import { cn } from "cn";
import { useEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";

import { fetchDefaults, getSettings } from "../stash.js";
import { CompactResults } from "./components/compact-results.jsx";
import { SearchBox, SearchOutput, useSearch } from "./components/search.jsx";
import { Settings } from "./components/settings.jsx";
import { BackIcon, GearIcon } from "./components/toolbar-icons.jsx";

// to panel.js, whatever page it's on; there's nothing private in these
const tellFrame = (type) => window.parent.postMessage({ falcon: type }, "*");

// the tab it's in (panel.js puts it in the address): the last search is the tab's
const LAST_KEY = `lastSearch:${location.hash.slice(1)}`;

export function Panel({ initial }) {
  // a ref: the settings are read at each search, so a saved change applies at once
  const settings = useRef(initial);
  const [inSettings, setInSettings] = useState(false);
  const [serverDefault, setServerDefault] = useState(null); // the server's startStopped, once read
  const [override, setOverride] = useState(initial.startStoppedOverride);
  const [defaultsError, setDefaultsError] = useState(null);
  const search = useSearch({ settings: () => settings.current, lastKey: LAST_KEY });

  async function loadDefaults() {
    try {
      setServerDefault(Boolean((await fetchDefaults(settings.current)).startStopped));
      setDefaultsError(null);
    } catch (error) {
      setServerDefault(null);
      setDefaultsError(`Server setting: ${error.message}`);
    }
  }

  function typeHere() {
    flushSync(() => setInSettings(false));
    search.input.current.focus();
    search.input.current.select();
  }

  useEffect(() => {
    const fromFrame = (event) => {
      if (event.source === window.parent && event.data?.falcon === "focus") typeHere();
    };
    // Esc folds the panel away; in a filled search box it empties that first
    const onKey = (event) => {
      if (event.key === "Escape" && !event.target.value) tellFrame("fold");
    };
    // another tab's panel saved settings
    const onStored = async (changes, area) => {
      if (area !== "local" || !["stashUrl", "apiKey", "startStoppedOverride"].some((key) => key in changes)) return;
      settings.current = await getSettings();
      setOverride(settings.current.startStoppedOverride);
    };
    window.addEventListener("message", fromFrame);
    window.addEventListener("keydown", onKey);
    chrome.storage.onChanged.addListener(onStored);
    tellFrame("ready");
    search.restore();
    loadDefaults();
    return () => {
      window.removeEventListener("message", fromFrame);
      window.removeEventListener("keydown", onKey);
      chrome.storage.onChanged.removeListener(onStored);
    };
  }, []);

  async function setStartNow(startNow) {
    await chrome.storage.local.set({ startStoppedOverride: !startNow });
    setOverride(!startNow);
  }

  async function useServerSetting() {
    await chrome.storage.local.remove("startStoppedOverride");
    setOverride(null);
  }

  async function saveConnection(values) {
    await chrome.storage.local.set(values);
    settings.current = { ...settings.current, ...values };
    await loadDefaults();
    search.rerun();
  }

  async function openBench() {
    // the bench starts with what was searched here
    await chrome.storage.session.set({ "lastSearch:bench": search.text.trim() });
    await chrome.tabs.create({ url: chrome.runtime.getURL("bench.html") });
  }

  return (
    <div className="flex h-full flex-col gap-3 p-3">
      <div className="flex items-center gap-2">
        {/* hidden, not removed, in settings: the box keeps its element */}
        <SearchBox search={search} className={inSettings ? "hidden" : undefined} />
        {inSettings && <h1 className="flex-1 text-base font-semibold">Settings</h1>}
        <button
          type="button"
          className={cn("toolbar-button", inSettings && "active", defaultsError && !inSettings && "text-destructive!")}
          aria-label={inSettings ? "Back to search" : "Settings"}
          title={inSettings ? "Back to search" : "Settings"}
          onClick={() => (inSettings ? typeHere() : setInSettings(true))}
        >
          {inSettings ? <BackIcon /> : <GearIcon />}
        </button>
      </div>
      {inSettings ? (
        <div className="min-h-0 flex-1 animate-in overflow-y-auto px-1 pb-1 duration-200 fade-in slide-in-from-right-2">
          <Settings
            settings={settings.current}
            override={override}
            serverDefault={serverDefault}
            defaultsError={defaultsError}
            onStart={setStartNow}
            onReset={useServerSetting}
            onSave={saveConnection}
            onFold={() => tellFrame("fold")}
            onBench={openBench}
          />
        </div>
      ) : (
        <SearchOutput output={search.output} className="min-h-0 flex-1 overflow-y-auto">
          {({ query, result }) => (
            <CompactResults query={query} result={result} settings={settings.current} />
          )}
        </SearchOutput>
      )}
    </div>
  );
}
