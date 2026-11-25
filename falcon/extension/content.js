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

  const STYLE = `
    :host { all: initial; }
    .stack { position: fixed; right: 16px; bottom: 16px; z-index: 2147483647;
      display: flex; flex-direction: column; gap: 8px; align-items: flex-end;
      max-width: min(420px, calc(100vw - 32px)); pointer-events: none; }
    .toast { pointer-events: auto; cursor: pointer; box-sizing: border-box; width: 100%;
      position: relative; display: flex; gap: 10px; align-items: flex-start;
      padding: 10px 14px 10px 12px; border-radius: 8px; border-left: 4px solid #2e7d32;
      background: #1f2328; color: #f0f3f6; box-shadow: 0 6px 24px rgba(0,0,0,.35);
      font: 13px/1.4 system-ui, -apple-system, "Segoe UI", sans-serif;
      opacity: 0; transform: translateY(8px); transition: opacity .18s, transform .18s; }
    .toast.shown { opacity: 1; transform: none; }
    .toast.error { border-left-color: #e5534b; }
    .toast.choice { cursor: default; padding-right: 30px; }
    .logo { flex: none; width: 24px; height: 24px; border-radius: 5px; }
    .body { min-width: 0; flex: 1; }
    .title { font-weight: 600; overflow-wrap: anywhere; }
    .message { margin-top: 2px; color: #c5ccd3; white-space: pre-line; overflow-wrap: anywhere; }
    .hint { margin-top: 4px; font-size: 11px; color: #8b949e; }
    .close { position: absolute; top: 4px; right: 6px; border: 0; background: none;
      color: #8b949e; font: 18px/1 system-ui, sans-serif; cursor: pointer; padding: 2px 4px; }
    .close:hover { color: #f0f3f6; }
    .ask { margin-top: 8px; color: #c5ccd3; }
    .picks { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 4px; }
    .picks button { font: 600 12px/1 system-ui, sans-serif; color: #f0f3f6; cursor: pointer;
      background: #2a2f37; border: 1px solid #3a404a; border-radius: 5px; padding: 6px 10px; }
    .picks button:hover { border-color: #ff1f3d; }
    .picks button.on { background: #ff1f3d; border-color: #ff1f3d; color: #fff; }
    .picks button:disabled { opacity: .6; cursor: progress; }
    .status { margin-top: 6px; font-size: 12px; color: #8b949e; }
    .status.ok { color: #7ee2a0; }
    .status.bad { color: #ff8a80; }
  `;

  let stack = null;

  function getStack() {
    if (stack?.isConnected) return stack;
    const host = document.createElement("falcon-toasts");
    const root = host.attachShadow({ mode: "closed" });
    const style = document.createElement("style");
    style.textContent = STYLE;
    stack = document.createElement("div");
    stack.className = "stack";
    root.append(style, stack);
    (document.body ?? document.documentElement).append(host);
    return stack;
  }

  function el(tag, className, text) {
    const node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined) node.textContent = text;
    return node;
  }

  // The destination buttons: "No copy" and one per destination; the planned
  // default (or "No copy") is chosen at first. A pick asks the service worker to
  // plan the copy, and calls onPick (so the toast stops timing out).
  function addPicks(body, { hash, name, destinations, planned }, onPick) {
    body.append(el("div", "ask", "Copy to this PC when it's done?"));
    const picks = el("div", "picks");
    const status = el("div", "status");
    const buttons = [];
    let chosen = planned || "";
    if (chosen) {
      status.className = "status ok";
      status.textContent = `Will copy to ${chosen} when done (the default)`;
    }
    const choices = ["", ...destinations];
    for (const destination of choices) {
      const button = el("button", destination === chosen ? "on" : "", destination || "No copy");
      button.type = "button";
      button.addEventListener("click", async (event) => {
        event.stopPropagation();
        onPick();
        if (destination === chosen) return;
        for (const b of buttons) b.disabled = true;
        status.className = "status";
        status.textContent = "…";
        let answer;
        try {
          answer = await chrome.runtime.sendMessage({ type: "falcon-plan", hash, name, destination });
        } catch (error) {
          answer = { ok: false, text: `Falcon didn't answer (${error.message}). Reload the page?` };
        }
        for (const b of buttons) b.disabled = false;
        if (answer?.ok) {
          chosen = destination;
          buttons.forEach((b, i) => b.classList.toggle("on", choices[i] === chosen));
        }
        status.className = `status ${answer?.ok ? "ok" : "bad"}`;
        status.textContent = answer?.text ?? "No answer from Falcon";
      });
      buttons.push(button);
      picks.append(button);
    }
    body.append(picks, status);
  }

  function showToast(toast) {
    const { level, title, message, durationMs } = toast;
    const choice = level !== "error" && toast.hash && toast.destinations?.length > 0;
    const node = el("div", `toast ${level === "error" ? "error" : "ok"}${choice ? " choice" : ""}`);
    node.setAttribute("role", level === "error" ? "alert" : "status");
    // the falcon logo (red on black, the PB Blackhole theme's colours)
    const logo = el("img", "logo");
    logo.alt = "";
    logo.src = chrome.runtime.getURL("icons/falcon-32.png");
    const body = el("div", "body");
    node.append(logo, body);
    body.append(el("div", "title", title));
    if (message) body.append(el("div", "message", message));

    const dismiss = () => {
      node.classList.remove("shown");
      setTimeout(() => node.remove(), 200);
    };
    if (choice) {
      // stays until dismissed (a click on the toast itself doesn't close it), or,
      // with the default planned, until durationMs unless a destination is clicked
      const timer = durationMs > 0 ? setTimeout(dismiss, durationMs) : 0;
      addPicks(body, toast, () => clearTimeout(timer));
      const close = el("button", "close", "\u00d7");
      close.type = "button";
      close.title = "Dismiss";
      close.addEventListener("click", dismiss);
      node.append(close);
    } else {
      if (level === "error") body.append(el("div", "hint", "Click to dismiss"));
      node.addEventListener("click", dismiss);
      setTimeout(dismiss, durationMs > 0 ? durationMs : 5000);
    }
    getStack().append(node);
    requestAnimationFrame(() => node.classList.add("shown"));
  }

  if (window === window.top) {
    chrome.runtime.onMessage.addListener((message, sender) => {
      if (sender.id !== chrome.runtime.id || message?.type !== "falcon-toast") return;
      showToast(message);
    });
  }
})();
