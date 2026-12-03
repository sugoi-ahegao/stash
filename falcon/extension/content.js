// Catches magnet link clicks on every page and frame and hands them to
// Falcon's service worker instead of the OS, and shows the worker's results
// as toasts in the top frame. A classic script (content scripts can't be
// modules), so it repeats the one check it needs.
(() => {
  function findMagnetLink(event) {
    // composedPath also sees links inside shadow DOM.
    for (const node of event.composedPath()) {
      if (node instanceof HTMLAnchorElement || node instanceof SVGAElement) {
        const href = typeof node.href === "string" ? node.href : node.href?.baseVal;
        if (href && /^magnet:/i.test(href.trim())) return href.trim();
      }
    }
    return null;
  }

  function onLinkClick(event) {
    if (event.type === "auxclick" && event.button !== 1) return;
    const magnet = findMagnetLink(event);
    // After the extension reloads, this old copy can't reach it: let the
    // click through so it isn't lost.
    if (!magnet || !chrome.runtime?.id) return;

    event.preventDefault();
    event.stopImmediatePropagation();
    try {
      chrome.runtime.sendMessage({ type: "magnet", magnet }).catch(() => {});
    } catch {
      // context invalidated between the check and the send
    }
  }

  // On window, in the capture phase, to run before the page's own handlers.
  window.addEventListener("click", onLinkClick, true);
  window.addEventListener("auxclick", onLinkClick, true);
  // ---- toasts --------------------------------------------------------------
  // Drawn in a closed shadow root so the page's CSS can't reach them.

  const SHOWN_AT_ONCE = 3; // older ones go

  // Black, thin grey lines and a red that glows: the panel's theme (src/index.css).
  // The stack is the page's corner, or with Falcon on here (panel.js): .stacked,
  // on top of the panel (or the launcher).
  // A .row opens from no height, so what's above it moves rather than jumps.
  const STYLE = `
    :host { all: initial; display: contents; }
    .stack { display: flex; flex-direction: column; justify-content: flex-end; min-height: 0; width: 100%;
      pointer-events: none; font: 13px/1.4 -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; }
    .stack.corner { position: fixed; right: 16px; bottom: 8px; z-index: 2147483647; width: min(380px, calc(100vw - 32px)); }
    .row { display: grid; grid-template-rows: 0fr; flex: none; opacity: 0; pointer-events: auto;
      transition: grid-template-rows .22s ease, opacity .18s ease, transform .22s cubic-bezier(.2, .8, .2, 1),
        clip-path .26s cubic-bezier(.2, .8, .2, 1); }
    .row.shown { grid-template-rows: 1fr; opacity: 1; }
    .clip { min-height: 0; overflow: hidden; }
    .toast { box-sizing: border-box; position: relative; display: flex; gap: 10px; align-items: flex-start;
      margin-bottom: 8px; padding: 9px 30px 9px 11px; border-radius: 8px; border: 1px solid #2e2e33;
      border-left: 3px solid #2fbf71; background: #0a0a0b; color: #ececec; text-align: left; cursor: pointer;
      transition: border-color .15s ease, background .15s ease; }
    .toast:hover { background: #151517; }
    .toast.already { border-left-color: #8c8c90; }
    .toast.error { border-color: #6e1220; border-left: 3px solid #ff1f3d; background: #1c080c; }
    .logo { flex: none; width: 24px; height: 24px; margin-top: 3px; border-radius: 5px; }
    .body { min-width: 0; flex: 1; }
    .title { font-weight: 600; overflow-wrap: anywhere; }
    .linked .title { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
    .message { margin-top: 2px; color: #b9b9bd; white-space: pre-line; overflow-wrap: anywhere; }
    .line { display: flex; flex-wrap: wrap; align-items: center; column-gap: 8px; margin-top: 2px; font-size: 12px; color: #8c8c90; }
    .state { color: #2fbf71; }
    .already .state { color: #ececec; }
    .plan { font-weight: 600; color: #ececec; white-space: nowrap; }
    .change { font: inherit; padding: 1px 8px; border: 1px solid #2e2e33; border-radius: 999px; background: none;
      color: #8c8c90; cursor: pointer; transition: color .15s ease, border-color .15s ease; }
    .change:hover { color: #ececec; border-color: #ff1f3d; }
    .hint { margin-top: 4px; font-size: 11px; color: #8c8c90; }
    .close { position: absolute; top: 4px; right: 6px; border: 0; background: none;
      color: #8c8c90; font: 18px/1 system-ui, sans-serif; cursor: pointer; padding: 2px 4px; }
    .close:hover { color: #ff5c70; }
    [hidden] { display: none !important; }
    .choose { margin-top: 8px; cursor: default; }
    .picks { display: flex; flex-wrap: wrap; gap: 6px; }
    .picks button { font-family: inherit; font-size: 12px; font-weight: 600; line-height: 1; color: #ececec; cursor: pointer;
      background: #151517; border: 1px solid #232326; border-radius: 999px; padding: 7px 12px;
      transition: border-color .15s ease, background .15s ease; }
    .picks button:hover { border-color: #ff1f3d; }
    .picks button.on { background: #c4102a; border-color: #c4102a; color: #fff; }
    .picks button:disabled { opacity: .6; cursor: progress; }
    .status { margin-top: 6px; font-size: 12px; color: #8c8c90; }
    .status:empty { display: none; }
    .status.bad { color: #ff5c70; }

    .corner .toast { box-shadow: 0 8px 28px rgb(0 0 0 / .6); }

    @media (prefers-reduced-motion: reduce) { .row { transition: none; } }
  `;

  let host = null;
  let stack = null;

  function getStack() {
    if (host?.isConnected) return stack;
    host = document.createElement("falcon-toasts");
    const root = host.attachShadow({ mode: "closed" });
    const style = document.createElement("style");
    style.textContent = STYLE;
    stack = document.createElement("div");
    root.append(style, stack);
    (document.body ?? document.documentElement).append(host);
    place();
    return stack;
  }

  // Moves the toasts to where Falcon in this page wants them (panel.js calls
  // this whenever it changes; a toast already up goes along).
  function place() {
    if (!host) return;
    const spot = globalThis.falconPanel?.toastSpot() ?? null;
    const parent = spot?.slot ?? document.body ?? document.documentElement;
    if (host.parentNode !== parent) parent.append(host);
    stack.className = `stack ${spot ? "stacked" : "corner"}`;
  }

  globalThis.falconToasts = { place };

  function el(tag, className, text) {
    const node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined) node.textContent = text;
    return node;
  }

  function button(className, text, onClick) {
    const node = el("button", className, text);
    node.type = "button";
    node.addEventListener("click", (event) => {
      event.stopPropagation(); // not a click on the toast
      onClick();
    });
    return node;
  }

  const send = (message) => {
    try {
      return chrome.runtime.sendMessage(message);
    } catch (error) {
      return Promise.reject(error); // the extension was reloaded
    }
  };

  // Where the copy will go ("→ E"), with "change" to open the choices: "No copy"
  // and one per destination. Nothing but a pick there changes the plan. hold and
  // release stop and restart the toast's timeout.
  function addPlan(line, body, { hash, name, destinations, planned }, { hold, release }) {
    let chosen = planned || "";
    const arrow = el("span", "plan");
    const choose = el("div", "choose");
    const picks = el("div", "picks");
    const status = el("div", "status");
    const buttons = [];
    const choices = ["", ...destinations];
    const show = () => {
      arrow.textContent = `→ ${chosen || "no copy"}`;
      buttons.forEach((b, i) => b.classList.toggle("on", choices[i] === chosen));
    };
    const open = (on) => {
      choose.hidden = !on;
      change.textContent = on ? "keep" : "change";
      if (on) hold("choosing");
      else release("choosing");
    };
    const change = button("change", "change", () => open(choose.hidden));
    for (const destination of choices) {
      const pick = button("", destination || "No copy", async () => {
        if (destination === chosen) return open(false);
        for (const b of buttons) b.disabled = true;
        status.className = "status";
        status.textContent = "…";
        let answer;
        try {
          answer = await send({ type: "falcon-plan", hash, name, destination });
        } catch (error) {
          answer = { ok: false, text: `Falcon didn't answer (${error.message}). Reload the page?` };
        }
        for (const b of buttons) b.disabled = false;
        status.className = `status ${answer?.ok ? "" : "bad"}`;
        status.textContent = answer?.text ?? "No answer from Falcon";
        if (!answer?.ok) return;
        chosen = destination;
        show();
        open(false);
      });
      buttons.push(pick);
      picks.append(pick);
    }
    choose.hidden = true;
    choose.addEventListener("click", (event) => event.stopPropagation());
    choose.append(picks);
    line.append(arrow, change);
    body.append(choose, status);
    show();
  }

  const STATES = { added: "Added to Pi", stopped: "Added to Pi, stopped", already: "Already on the Pi" };

  // A toast with a torrent's hash opens it on Stash's Falcon page when clicked;
  // any other is dismissed.
  function showToast(toast) {
    const { level, title, message, durationMs, hash, state, destinations } = toast;
    const linked = level !== "error" && Boolean(hash);
    const row = el("div", "row");
    const clip = el("div", "clip");
    const node = el("div", `toast ${level === "error" ? "error" : "ok"}${linked ? " linked" : ""}${state === "already" ? " already" : ""}`);
    node.setAttribute("role", level === "error" ? "alert" : "status");
    // the falcon logo
    const logo = el("img", "logo");
    logo.alt = "";
    logo.src = chrome.runtime.getURL("icons/falcon-32.png");
    const body = el("div", "body");
    node.append(logo, body);
    clip.append(node);
    row.append(clip);

    let timer = 0;
    const holds = new Set();
    const dismiss = () => {
      clearTimeout(timer);
      row.classList.remove("shown");
      row.dataset.going = "";
      setTimeout(() => row.remove(), 300);
    };
    // it goes by itself, but not while the pointer is on it or a choice is open
    const wait = () => {
      clearTimeout(timer);
      if (!holds.size) timer = setTimeout(dismiss, durationMs > 0 ? durationMs : 5000);
    };
    const hold = (why) => {
      holds.add(why);
      clearTimeout(timer);
    };
    const release = (why) => holds.delete(why) && wait();
    node.addEventListener("pointerenter", () => hold("pointer"));
    node.addEventListener("pointerleave", () => release("pointer"));

    if (linked) {
      const name = el("div", "title", toast.name || title);
      name.title = toast.name || title;
      const line = el("div", "line");
      line.append(el("span", "state", STATES[state] ?? STATES.added));
      body.append(name, line);
      if (destinations?.length) addPlan(line, body, toast, { hold, release });
      node.title = "Open it on Stash's Falcon page";
    } else {
      body.append(el("div", "title", title));
      if (message) body.append(el("div", "message", message));
      if (level === "error") body.append(el("div", "hint", "Click to dismiss"));
    }
    node.addEventListener("click", () => {
      if (linked) send({ type: "falcon-open", hash }).catch(() => {});
      dismiss();
    });
    const close = button("close", "×", dismiss);
    close.title = "Dismiss";
    node.append(close);

    const into = getStack();
    place();
    into.append(row);
    const up = [...into.children].filter((child) => !("going" in child.dataset));
    for (const old of up.slice(0, -SHOWN_AT_ONCE)) {
      old.dataset.going = "";
      old.classList.remove("shown");
      setTimeout(() => old.remove(), 300);
    }
    wait();
    // two frames: the first paints it closed, so that it opens
    requestAnimationFrame(() => requestAnimationFrame(() => row.classList.add("shown")));
  }

  if (window === window.top) {
    chrome.runtime.onMessage.addListener((message, sender) => {
      if (sender.id !== chrome.runtime.id || message?.type !== "falcon-toast") return;
      showToast(message);
    });
  }
})();
