import { normalizeStashUrl } from "./lib.js";
import { fetchDefaults, getSettings } from "./stash.js";

const $ = (id) => document.getElementById(id);
const checkbox = $("startStopped");

let settings;
let serverDefault = null; // the server's startStopped, once read
let override = null; // true / false when toggled here, null to follow the server

function render() {
  checkbox.checked = override ?? serverDefault ?? false;
  const overridden = override !== null;
  $("source").textContent = overridden
    ? "override"
    : serverDefault === null
      ? "server default (not read)"
      : "server default";
  $("source").parentElement.classList.toggle("override", overridden);
  $("reset").hidden = !overridden;
}

function showDefaultsError(message) {
  $("defaultsError").textContent = message ?? "";
  $("defaultsError").hidden = !message;
}

async function loadDefaults() {
  try {
    serverDefault = Boolean((await fetchDefaults(settings)).startStopped);
    showDefaultsError(null);
  } catch (error) {
    serverDefault = null;
    showDefaultsError(`Server default: ${error.message}`);
    $("settings").open = true;
  }
  render();
}

function formSettings() {
  return { stashUrl: normalizeStashUrl($("stashUrl").value), apiKey: $("apiKey").value.trim() };
}

function setStatus(text, kind) {
  $("settingsStatus").textContent = text;
  $("settingsStatus").className = `status ${kind ?? ""}`;
}

checkbox.addEventListener("change", async () => {
  override = checkbox.checked;
  await chrome.storage.local.set({ startStoppedOverride: override });
  render();
});

$("reset").addEventListener("click", async () => {
  override = null;
  await chrome.storage.local.remove("startStoppedOverride");
  render();
});

$("settingsForm").addEventListener("submit", async (event) => {
  event.preventDefault();
  const values = formSettings();
  await chrome.storage.local.set(values);
  settings = { ...settings, ...values };
  $("stashUrl").value = values.stashUrl;
  setStatus("Saved.", "ok");
  await loadDefaults();
});

$("test").addEventListener("click", async () => {
  const button = $("test");
  button.disabled = true;
  setStatus("Testing…");
  try {
    const defaults = await fetchDefaults(formSettings());
    setStatus(`ok: Stash answered (start stopped by default: ${defaults.startStopped ? "yes" : "no"})`, "ok");
  } catch (error) {
    setStatus(error.message, "fail");
  } finally {
    button.disabled = false;
  }
});

settings = await getSettings();
override = settings.startStoppedOverride;
$("stashUrl").value = settings.stashUrl;
$("apiKey").value = settings.apiKey;
render();
await loadDefaults();
