// The floating search panel in the page: a corner launcher that opens and closes
// a frame of panel.html (the React panel) above it, with a bar to drag it by. The frame is
// the extension's own page, so the site can't read the results or the API key
// in thumbnail addresses, style it, or see what's typed. Nothing is added to a
// page unless the panel is turned on in that tab (background.js: the icon and
// the shortcut). A classic script (content scripts can't be modules).
(() => {
  // one copy per page; a copy whose extension has since been reloaded is dead
  if (window !== window.top || globalThis.falconPanelAlive?.()) return;
  if (!(document.documentElement instanceof HTMLElement)) return;
  const { runtime } = chrome;
  globalThis.falconPanelAlive = () => Boolean(runtime.id);

  const ORIGIN = new URL(chrome.runtime.getURL("")).origin;
  const EDGE = 8; // the least room left around it, and between its parts
  const DRAG_PX = 4; // a press that moves less is a click
  const LAUNCHER = 48; // as in STYLE
  const HEIGHT = 580; // the open panel's, when there's room
  const ROOM = 360; // the least kept above the launcher for the panel and toasts

  // Black, thin grey lines and a red that glows: the fork's PB Blackhole theme
  // (ui/v2.5/src/styles/themes/_pb.scss), as in src/index.css. .at is a column
  // from the top of the window down to the launcher: toasts, panel, launcher.
  // The toasts sit on whatever is under them and go where it goes, and the
  // panel gives up height before anything leaves the screen.
  const STYLE = `
    :host { all: initial !important; }
    .at { position: fixed; top: ${EDGE}px; z-index: 2147483646; display: flex; flex-direction: column;
      justify-content: flex-end; width: min(420px, calc(100vw - 32px)); pointer-events: none;
      font: 13px/1.4 -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; }
    .at[data-side="right"] { right: 16px; align-items: flex-end; }
    .at[data-side="left"] { left: 16px; align-items: flex-start; }
    .stacked { display: flex; flex-direction: column; justify-content: flex-end; flex: 0 1 auto; min-height: 0;
      width: 100%; overflow: hidden; }
    .fold { position: relative; flex: 0 1000 0px; min-height: 0; width: 100%; transition: flex-basis .22s ease; }
    .open .fold { flex-basis: ${HEIGHT + EDGE}px; }
    .box { position: absolute; inset: 0 0 ${EDGE}px 0; display: flex; flex-direction: column; overflow: hidden;
      border-radius: 8px; border: 1px solid #232326; background: #000; box-shadow: 0 12px 40px rgb(0 0 0 / .65);
      pointer-events: auto; visibility: hidden; opacity: 0; transform: translateY(8px) scale(.94);
      transition: opacity .18s ease, transform .2s cubic-bezier(.2, .8, .2, 1), visibility 0s linear .2s; }
    .open .box { visibility: visible; opacity: 1; transform: none;
      transition: opacity .18s ease, transform .2s cubic-bezier(.2, .8, .2, 1); }
    .at[data-side="right"] .box { transform-origin: 100% 100%; }
    .at[data-side="left"] .box { transform-origin: 0 100%; }
    .launcher { flex: none; display: flex; align-items: center; justify-content: center; width: ${LAUNCHER}px;
      height: ${LAUNCHER}px; padding: 0; border-radius: 50%; border: 2px solid #ff1f3d; background: #000;
      box-shadow: 0 4px 16px rgb(0 0 0 / .6); cursor: pointer; touch-action: none; pointer-events: auto;
      transition: transform .15s ease, box-shadow .2s ease; animation: appear .18s ease; }
    .launcher:hover { transform: scale(1.06); box-shadow: 0 0 6px rgb(255 31 61 / .75), 0 0 18px rgb(255 31 61 / .35); }
    .open .launcher { box-shadow: 0 0 6px rgb(255 31 61 / .75), 0 0 18px rgb(255 31 61 / .35); }
    .launcher img { width: 28px; height: 28px; border-radius: 6px; pointer-events: none; }
    @keyframes appear { from { opacity: 0; transform: scale(.8); } }
    .bar { display: flex; flex: none; align-items: center; gap: 6px; padding: 5px 6px 5px 12px; cursor: grab;
      user-select: none; touch-action: none; color: #ececec; background: #000; border-bottom: 1px solid #232326; }
    .bar img { width: 16px; height: 16px; border-radius: 3px; pointer-events: none; }
    .name { flex: 1; font-weight: 600; }
    .bar button { width: 24px; height: 24px; border: 0; border-radius: 999px; background: none; cursor: pointer;
      color: #8c8c90; font: 16px/1 system-ui, sans-serif; transition: background .15s ease, color .15s ease; }
    .bar button:hover { background: rgb(255 31 61 / .15); color: #ff5c70; }
    iframe { flex: 1; min-height: 0; width: 100%; border: 0; color-scheme: dark; background: #000; }
    .dragging, .dragging .bar, .dragging .launcher { cursor: grabbing; }
    .dragging iframe { pointer-events: none; }
    @media (prefers-reduced-motion: reduce) { .fold, .box, .open .box, .launcher, .bar button { animation: none; transition: none; } }
  `;

  // stored for every tab: where the launcher docks and (dev build's gear) how toasts show
  const shared = { panelAt: { side: "right", bottom: 16 } };
  // this tab's own, kept by the service worker
  const state = { on: false, open: false, tabId: null };
  let ui = null; // { host, at, launcher, stacked, box, frame, ready }
  let wantFocus = false;

  const tell = (message) => {
    try {
      return chrome.runtime.sendMessage(message).catch(() => null);
    } catch {
      return Promise.resolve(null); // the extension was reloaded
    }
  };

  // on and open: this tab's only
  const save = (values) => {
    Object.assign(state, values);
    render();
    tell({ type: "falcon-panel-set", on: state.on, open: state.open });
  };

  const dock = (at) => {
    Object.assign(shared, { panelAt: at });
    render();
    chrome.storage.local.set({ panelAt: at }).catch(() => {});
  };

  function el(tag, props, ...children) {
    const node = Object.assign(document.createElement(tag), props);
    node.append(...children);
    return node;
  }

  const logo = () => el("img", { alt: "", src: chrome.runtime.getURL("icons/falcon-32.png") });

  function build() {
    // one left behind by this extension before it was reloaded
    for (const old of document.querySelectorAll(`falcon-panel[data-ext="${chrome.runtime.id}"]`)) old.remove();
    const host = document.createElement("falcon-panel");
    host.dataset.ext = chrome.runtime.id;
    const root = host.attachShadow({ mode: "closed" });
    const launcher = el("button", { type: "button", className: "launcher", title: "Falcon: do I have this?" }, logo());
    const off = el("button", { type: "button", title: "Turn Falcon off in this tab", textContent: "×" });
    const bar = el("div", { className: "bar" }, logo(), el("span", { className: "name", textContent: "Falcon" }), off);
    const box = el("div", { className: "box" }, bar);
    const stacked = el("div", { className: "stacked" });
    const at = el("div", { className: "at" }, stacked, el("div", { className: "fold" }, box), launcher);
    root.append(el("style", { textContent: STYLE }), at);
    ui = { host, at, launcher, stacked, box, frame: null, ready: false };

    // the launcher only opens and closes; turning Falcon on and off is the icon's
    const toggle = () => {
      wantFocus = !state.open;
      save({ open: !state.open });
    };
    off.addEventListener("click", () => save({ on: false, open: false }));
    draggable(launcher, toggle);
    draggable(bar);
    // a click from the keyboard; the mouse's is handled as the press ends
    launcher.addEventListener("click", (event) => event.detail === 0 && toggle());
    document.documentElement.append(host);
  }

  // Dragging moves the whole thing; let go, and the launcher docks to the nearer side.
  function draggable(handle, onClick) {
    handle.addEventListener("pointerdown", (down) => {
      if (down.button !== 0 || (handle !== down.target && down.target.closest("button"))) return;
      const { at, launcher } = ui;
      let moved = false;
      handle.setPointerCapture(down.pointerId);
      const move = (event) => {
        const dx = event.clientX - down.clientX;
        const dy = event.clientY - down.clientY;
        if (!moved && Math.hypot(dx, dy) < DRAG_PX) return;
        moved = true;
        at.classList.add("dragging");
        at.style.transform = `translate(${dx}px, ${dy}px)`;
      };
      const end = (event) => {
        handle.removeEventListener("pointermove", move);
        handle.removeEventListener("pointerup", end);
        handle.removeEventListener("pointercancel", end);
        if (!moved) {
          if (event.type === "pointerup") onClick?.();
          return;
        }
        const now = launcher.getBoundingClientRect();
        at.classList.remove("dragging");
        at.style.transform = "";
        const side = now.left + now.width / 2 < document.documentElement.clientWidth / 2 ? "left" : "right";
        dock({ side, bottom: Math.max(EDGE, Math.round(window.innerHeight - now.bottom)) });
      };
      handle.addEventListener("pointermove", move);
      handle.addEventListener("pointerup", end);
      handle.addEventListener("pointercancel", end);
    });
  }

  // The launcher stays put when the panel opens, so it only docks low enough to
  // leave room above it.
  function place() {
    const { side, bottom } = shared.panelAt;
    ui.at.dataset.side = side;
    ui.at.style.bottom = `${Math.max(EDGE, Math.min(bottom, window.innerHeight - LAUNCHER - ROOM - 2 * EDGE))}px`;
  }

  // Where content.js puts its toasts with Falcon on in this page (null: the
  // corner of the page, as without it).
  globalThis.falconPanel = {
    toastSpot() {
      return ui && state.on ? { slot: ui.stacked } : null;
    },
  };

  function render() {
    if (!state.on) {
      const old = ui;
      ui = null;
      globalThis.falconToasts?.place(); // out of the panel before it goes
      old?.host.remove();
      return;
    }
    if (!ui?.host.isConnected) build();
    const { at } = ui;
    place();
    at.getBoundingClientRect(); // laid out closed first, so that a new one opens rather than appears
    at.classList.toggle("open", state.open);
    // the frame is made when first needed, and not in tabs nobody is looking at
    if (state.open && !ui.frame && !document.hidden) {
      const src = `${chrome.runtime.getURL("panel.html")}#${state.tabId}`;
      ui.frame = el("iframe", { title: "Falcon", allow: "", src });
      ui.box.append(ui.frame);
      // keys typed while it loads shouldn't reach the page
      if (wantFocus) ui.frame.focus();
    }
    globalThis.falconToasts?.place();
    focusSearch();
  }

  // Puts the caret in the panel's search box, once the frame is up.
  function focusSearch() {
    if (!wantFocus || !state.open || !ui?.ready) return;
    wantFocus = false;
    ui.frame.focus();
    ui.frame.contentWindow.postMessage({ falcon: "focus" }, ORIGIN);
  }

  window.addEventListener("message", (event) => {
    if (!ui?.frame || event.source !== ui.frame.contentWindow || event.origin !== ORIGIN) return;
    if (event.data?.falcon === "ready") {
      ui.ready = true;
      focusSearch();
    } else if (event.data?.falcon === "fold") {
      save({ open: false });
      window.focus();
    }
  });

  window.addEventListener("resize", () => ui && render());
  document.addEventListener("visibilitychange", () => !document.hidden && ui && render());

  // the icon or the shortcut, by way of the service worker
  chrome.runtime.onMessage.addListener((message, sender, sendResponse) => {
    if (sender.id !== chrome.runtime.id || message?.type !== "falcon-panel") return;
    const { on, open, tabId } = message;
    if (open) wantFocus = true;
    Object.assign(state, { on, open, tabId });
    render();
    sendResponse(true);
  });

  chrome.storage.onChanged.addListener((changes, area) => {
    if (area !== "local") return;
    const ours = Object.keys(shared).filter((key) => key in changes);
    if (!ours.length) return;
    for (const key of ours) shared[key] = changes[key].newValue ?? shared[key];
    if (ui) render();
  });

  // what this tab had: a new page in it, or one brought back from history
  async function load() {
    const [stored, mine] = await Promise.all([
      chrome.storage.local.get(Object.keys(shared)),
      tell({ type: "falcon-panel-state" }),
    ]);
    Object.assign(shared, stored);
    if (mine) Object.assign(state, mine);
    render();
  }

  window.addEventListener("pageshow", (event) => event.persisted && load());
  load();
})();
