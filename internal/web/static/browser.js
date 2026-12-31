"use strict";
// The built-in browser. Chromium runs on the server; this shows its picture and
// sends what the user does. Uses the helpers of app.js and desktop.js.

const browser = { ws: null, tabs: new Map(), active: 0, queue: [], status: null, view: { w: 0, h: 0 }, on: false };
const IS_MAC = /Mac|iPhone|iPad/.test(navigator.platform);

BUILTIN.browser.start = () => { browser.on = true; buildBrowser(); checkBrowser(); };
BUILTIN.browser.end = () => {
  browser.on = false;
  clearTimeout(browser.timer);
  if (browser.watch) browser.watch.disconnect();
  disconnectBrowser();
};

// Opens an address, or the page of an app, in a new tab. what is {url} or {app}.
function browse(what) {
  openBuiltin("browser");
  for (const t of browser.tabs.values()) if (what.app && t.app === what.app) { showTab(t.id); return; }
  tellBrowser({ do: "new", ...what });
}

/* ---- the parts of the window ---- */

function buildBrowser() {
  const sym = (text, label, onclick) => el("button", { type: "button", class: "sym", title: label, "aria-label": label, onclick }, text);
  const b = browser, here = (action) => () => tellBrowser({ do: action, tab: b.active });
  b.back = sym("←", "Back", here("back"));
  b.forward = sym("→", "Forward", here("forward"));
  b.reload = sym("⟳", "Reload", () => tellBrowser({ do: b.tabs.get(b.active).loading ? "stop" : "reload", tab: b.active }));
  b.address = el("input", { type: "text", inputMode: "url", placeholder: "Address, such as localhost:3000", "aria-label": "Address", autocomplete: "off", autocapitalize: "none", spellcheck: false, onfocus: () => b.address.select() });
  b.outside = el("button", { type: "button", onclick: () => pageInTab(b.tabs.get(b.active).app), title: "Open this app in a tab of your own browser" }, "Open outside");
  b.strip = el("div", { class: "tabs" });
  b.canvas = el("canvas", { "aria-label": "Page" });
  b.keys = el("textarea", { class: "keys", "aria-label": "Keyboard input for the page", autocomplete: "off", autocapitalize: "none", spellcheck: false });
  b.start = el("div", { class: "browser-start" });
  b.note = el("p", { class: "browser-note", role: "status", hidden: true });
  b.screen = el("div", { class: "screen" }, b.canvas, b.keys, b.start, b.note);
  const bar = el("form", { class: "browser-bar", onsubmit: (e) => {
    e.preventDefault();
    const url = b.address.value.trim();
    if (!url || !b.status || !b.status.ready) return;
    tellBrowser(b.active ? { do: "go", tab: b.active, url } : { do: "new", url });
    b.keys.focus({ preventScroll: true });
  } }, b.back, b.forward, b.reload, b.address, b.outside);
  $("part-browser").replaceChildren(b.strip, bar, b.screen);
  listenToBrowser();
  b.watch = new ResizeObserver(() => { clearTimeout(b.resizing); b.resizing = setTimeout(sizeBrowser, 120); });
  b.watch.observe(b.screen);
  renderTabs();
}

function browserNote(text) {
  const b = browser;
  clearTimeout(b.noting);
  b.note.textContent = text;
  b.note.hidden = !text;
  if (text) b.noting = setTimeout(() => { b.note.hidden = true; }, 7000);
}

function renderTabs() {
  const b = browser, t = b.tabs.get(b.active);
  b.strip.replaceChildren(...[...b.tabs.values()].map((x) => {
    const name = x.title || x.url.replace(/^https?:\/\//, "") || "New page";
    return el("div", { class: "tab" + (x.id === b.active ? " on" : "") }, el("button", { type: "button", "aria-pressed": String(x.id === b.active), title: name, onclick: () => showTab(x.id) }, name),
      el("button", { type: "button", class: "sym", "aria-label": "Close " + name, onclick: () => tellBrowser({ do: "close", tab: x.id }) }, "×"));
  }), el("button", { type: "button", class: "sym add", title: "New page", "aria-label": "New page", "aria-pressed": String(!b.active), onclick: () => showTab(0) }, "+"));
  b.back.disabled = !t || !t.back;
  b.forward.disabled = !t || !t.forward;
  b.reload.disabled = !t;
  b.reload.textContent = t && t.loading ? "×" : "⟳";
  b.outside.hidden = !t || !t.app;
  if (document.activeElement !== b.address || b.shown !== b.active) b.address.value = t ? t.url || "" : "";
  b.shown = b.active;
  b.start.hidden = !!t;
  b.canvas.hidden = !t;
  if (!t) renderStart();
}

function showTab(id) {
  const b = browser;
  if (id !== b.active) b.canvas.width = b.canvas.height = 0; // not the picture of another tab
  b.active = id;
  if (b.ws) tellBrowser(id ? { do: "show", tab: id } : { do: "hide" });
  renderTabs();
  if (!id) b.address.focus({ preventScroll: true });
}

/* ---- the first page ---- */

function renderStart() {
  const b = browser, s = b.status;
  if (!b.on) return;
  let parts;
  if (!s) parts = [el("p", { class: "muted" }, "Loading…")];
  else if (!s.ready) {
    const problem = s.error ? el("p", { class: "error", role: "alert" }, s.error) : null;
    parts = s.step ? [el("p", { role: "status" }, s.step + "…")] : s.docker.ok ? [el("h2", {}, "The browser is not installed yet"),
      el("p", {}, "It runs on your server, so it can open everything there. It needs about 1 GB of space, once."), problem,
      el("div", { class: "buttons" }, el("button", { class: "primary", onclick: async () => { try { await api("POST", "browser/install"); } catch (e) { alert(e.message); } checkBrowser(); } }, "Install the browser"))] :
      [el("h2", {}, "The browser needs Docker"), el("p", {}, s.docker.reason.replace(/^Fast installs needs Docker, which/, "Docker")),
        state.settings.installs ? el("div", { class: "buttons" }, el("button", { class: "primary", onclick: () => openBuiltin("installs") }, "Open Fast installs"), el("button", { onclick: checkBrowser }, "Try again")) : null];
  } else {
    const items = [...installed().filter((a) => a.has_page && a.state !== "stopped" && !a.action).map((a) => icon(a.id, a.name, () => browse({ app: a.id }))),
      ...tools.list.map((t) => icon(t.id, t.name, () => browse({ app: t.id }))),
      ...shortcuts.filter((c) => c.port && c.running).map((c) => icon("own-" + c.id, c.name, () => browse({ app: "shortcut-" + c.id })))];
    const taken = new Set([...installed().flatMap((a) => Object.values(a.chosen || {})), ...shortcuts.map((c) => c.port)]);
    const others = state.apps.filter((a) => a.mine && a.running && !["database", "system"].includes(a.category)).flatMap((a) => a.ports.filter((p) => !taken.has(p) && taken.add(p)).map((p) => [a.label || a.name, p]));
    parts = [items.length ? el("div", { class: "icons" }, ...items) : el("p", {}, "Your installed apps appear here. You can also type an address above."),
      others.length ? el("h2", {}, "Also running on this server") : null,
      others.length ? el("div", { class: "buttons" }, ...others.slice(0, 20).map(([name, port]) => el("button", { onclick: () => browse({ url: "localhost:" + port }) }, name, el("span", { class: "muted" }, " " + port)))) : null,
      el("p", { class: "hint" }, "This browser runs on your server and has no sound. localhost is your server here.")];
  }
  replaceRows(b.start, parts.filter(Boolean));
}

async function checkBrowser() {
  const b = browser;
  clearTimeout(b.timer);
  let s;
  try { s = await api("GET", "browser"); } catch { s = b.status; }
  if (!b.on) return;
  const fresh = s && s.ready && !(b.status && b.status.ready);
  b.status = s;
  if (fresh) connectBrowser();
  if (!b.active) renderStart();
  b.timer = setTimeout(checkBrowser, !s || s.step ? 1500 : 5000);
  if (s && s.ready) { clearTimeout(b.timer); b.timer = setTimeout(function again() { if (!b.active) renderStart(); b.timer = setTimeout(again, 3000); }, 3000); }
}

/* ---- connection ---- */

function tellBrowser(action) {
  const b = browser;
  if (b.ws && b.ws.readyState === WebSocket.OPEN && b.ready) { b.ws.send(JSON.stringify(action)); return; }
  if (action.do !== "new") return;
  b.queue.push(action);
  if (b.status && b.status.ready) connectBrowser();
}

function viewSize() {
  const r = browser.screen.getBoundingClientRect();
  return { w: Math.min(Math.max(Math.floor(r.width), 200), 2560), h: Math.min(Math.max(Math.floor(r.height), 150), 1600), scale: devicePixelRatio || 1, there: r.width > 0 };
}
function sizeBrowser() {
  const b = browser, v = viewSize();
  if (!b.ws) return;
  if (!v.there) { b.away = true; tellBrowser({ do: "hide" }); return; } // minimised
  if (v.w !== b.view.w || v.h !== b.view.h || v.scale !== b.view.scale) { b.view = v; tellBrowser({ do: "size", w: v.w, h: v.h, scale: v.scale }); }
  if (b.away) { b.away = false; if (b.active) tellBrowser({ do: "show", tab: b.active }); }
}

function disconnectBrowser() {
  const b = browser, ws = b.ws;
  b.ws = null;
  b.ready = false;
  b.tabs.clear();
  b.active = 0;
  b.queue = [];
  b.status = null;
  if (ws) ws.close();
}

async function connectBrowser() {
  const b = browser;
  if (b.ws || b.connecting) return;
  b.connecting = true;
  let ws;
  try { ws = await openSocket("browser/connect"); } catch (e) { browserNote(e.message); return; } finally { b.connecting = false; }
  if (!b.on) { ws.close(); return; }
  b.ws = ws;
  let problem = "", drawing = Promise.resolve();
  b.ready = false;
  browserNote("Starting the browser…");
  ws.onopen = () => { b.view = viewSize(); ws.send(JSON.stringify({ do: "size", w: b.view.w, h: b.view.h, scale: b.view.scale })); };
  ws.onmessage = (e) => {
    if (b.ws !== ws) return;
    if (typeof e.data !== "string") { drawing = drawing.then(() => drawBrowser(ws, e.data)).catch(() => {}); return; }
    const m = JSON.parse(e.data), t = b.tabs.get(m.tab);
    if (m.type === "ready") {
      b.ready = true;
      browserNote("");
      for (const a of b.queue.splice(0)) tellBrowser(a);
    } else if (m.type === "tab") {
      b.tabs.set(m.tab, { id: m.tab, url: m.url || "", title: m.title || "", app: m.app || "", loading: !!m.loading, back: !!m.back, forward: !!m.forward });
      if (m.active && b.active !== m.tab) { b.canvas.width = b.canvas.height = 0; b.active = m.tab; b.keys.focus({ preventScroll: true }); }
      renderTabs();
    } else if (m.type === "closed") {
      b.tabs.delete(m.tab);
      if (b.active === m.tab) showTab([...b.tabs.keys()].pop() || 0); else renderTabs();
    } else if (m.type === "cursor") {
      b.canvas.style.cursor = m.text;
      if (b.touched) { b.touched = false; if (m.text === "text") b.keys.focus({ preventScroll: true }); else b.keys.blur(); }
    } else if (m.type === "clipboard") {
      if (m.text) navigator.clipboard?.writeText(m.text).catch(() => browserNote("Your browser did not allow copying."));
      if (b.cut) { b.cut(); b.cut = null; }
    } else if (m.type === "dialog") {
      const text = `${t ? t.title || t.url : "The page"} says:\n\n${m.text || ""}`;
      let ok = true, answer = "";
      if (m.kind === "alert") alert(text); else if (m.kind === "prompt") { const a = prompt(text); ok = a !== null; answer = a || ""; } else ok = confirm(text);
      tellBrowser({ do: "dialog", tab: m.tab, ok, text: answer });
    } else if (m.type === "note") {
      browserNote(m.text + (t && t.app && m.text.startsWith("Files") ? " “Open outside” opens the app in your own browser, where that works." : ""));
    } else if (m.type === "error") {
      problem = m.text;
      browserNote(problem);
    }
  };
  ws.onclose = () => {
    if (b.ws !== ws) return;
    const again = [...b.tabs.values()].map((t) => (t.app ? { do: "new", app: t.app } : { do: "new", url: t.url })).filter((a) => a.app || a.url);
    const status = b.status;
    disconnectBrowser();
    b.status = status;
    renderTabs();
    b.start.prepend(el("div", { class: "notice stack" }, el("p", {}, problem || "The connection to the browser was lost."),
      el("div", { class: "buttons" }, el("button", { class: "primary", onclick: () => { b.queue = again; connectBrowser(); renderStart(); } }, again.length ? "Open the pages again" : "Connect again"))));
  };
}

async function drawBrowser(ws, data) {
  const b = browser, head = new DataView(data), id = head.getUint32(0), n = head.getUint32(4);
  try {
    const picture = await createImageBitmap(new Blob([new Uint8Array(data, 8)], { type: "image/jpeg" }));
    if (id === b.active) {
      if (b.canvas.width !== picture.width || b.canvas.height !== picture.height) { b.canvas.width = picture.width; b.canvas.height = picture.height; }
      b.canvas.getContext("2d", { alpha: false }).drawImage(picture, 0, 0);
    }
    picture.close();
  } finally { if (b.ws === ws) tellBrowser({ do: "ack", tab: id, n }); } // asks for the next one
}

/* ---- mouse, touch and keyboard ---- */

function listenToBrowser() {
  const b = browser, c = b.canvas, k = b.keys;
  const mods = (e) => (e.altKey && !e.getModifierState("AltGraph") ? 1 : 0) | (e.ctrlKey && !e.getModifierState("AltGraph") || IS_MAC && e.metaKey ? 2 : 0) | (e.shiftKey ? 8 : 0);
  const at = (e) => { const r = c.getBoundingClientRect(); return { x: (e.clientX - r.left) * b.view.w / r.width, y: (e.clientY - r.top) * b.view.h / r.height }; };
  const mouse = (type, e, more) => tellBrowser({ do: "mouse", tab: b.active, type, ...at(e), button: e.button, buttons: e.buttons, mods: mods(e), ...more });
  // Only the newest movement of each picture is sent.
  let waiting = {}, planned = false;
  const flush = () => { planned = false; const w = waiting; waiting = {}; if (w.move) tellBrowser(w.move); if (w.wheel) tellBrowser(w.wheel); };
  const later = () => { if (!planned) { planned = true; requestAnimationFrame(() => { if (planned) flush(); }); } };
  const wheel = (e, dx, dy) => {
    const w = waiting.wheel || { dx: 0, dy: 0 };
    waiting.wheel = { do: "wheel", tab: b.active, ...at(e), mods: mods(e), dx: w.dx + dx, dy: w.dy + dy };
    later();
  };
  let last = { t: 0, n: 0 }, touch = null;
  const clicks = (e) => { const same = e.timeStamp - last.t < 500 && last.button === e.button && Math.hypot(e.clientX - last.x, e.clientY - last.y) < 6; last = { t: e.timeStamp, x: e.clientX, y: e.clientY, button: e.button, n: same ? Math.min(last.n + 1, 3) : 1 }; return last.n; };
  c.addEventListener("mousedown", (e) => e.preventDefault()); // keeps the focus where the keyboard is read
  c.addEventListener("contextmenu", (e) => e.preventDefault());
  c.addEventListener("pointerdown", (e) => {
    c.setPointerCapture(e.pointerId);
    if (e.pointerType === "touch") { touch = { x: e.clientX, y: e.clientY, moved: false }; return; }
    k.focus({ preventScroll: true });
    flush();
    mouse("down", e, { clicks: clicks(e) });
  });
  c.addEventListener("pointermove", (e) => {
    if (e.pointerType === "touch") {
      if (!touch) return;
      const dx = touch.x - e.clientX, dy = touch.y - e.clientY;
      if (!touch.moved && Math.hypot(dx, dy) < 8) return;
      wheel(e, dx, dy);
      touch = { x: e.clientX, y: e.clientY, moved: true };
      return;
    }
    waiting.move = { do: "mouse", tab: b.active, type: "move", ...at(e), button: e.buttons & 1 ? 0 : e.buttons & 4 ? 1 : e.buttons & 2 ? 2 : -1, buttons: e.buttons, mods: mods(e) };
    later();
  });
  const up = (e) => {
    if (e.pointerType === "touch") {
      if (touch && !touch.moved && e.type === "pointerup") {
        b.touched = true;
        const n = clicks(e);
        mouse("move", e, { button: -1, buttons: 0 });
        mouse("down", e, { button: 0, buttons: 1, clicks: n });
        mouse("up", e, { button: 0, buttons: 0, clicks: n });
      }
      touch = null;
      return;
    }
    flush();
    mouse("up", e, { button: Math.max(e.button, 0), clicks: last.n });
  };
  c.addEventListener("pointerup", up);
  c.addEventListener("pointercancel", up);
  c.addEventListener("wheel", (e) => { e.preventDefault(); const m = [1, 40, b.view.h][e.deltaMode]; wheel(e, e.deltaX * m, e.deltaY * m); }, { passive: false });

  const press = (e, type, text) => tellBrowser({ do: "key", tab: b.active, type, key: e.key, code: e.code, vk: e.keyCode, mods: mods(e), text });
  const down = new Set();
  // Keyboards of phones and of some languages only give text, not keys. The
  // space is there so that deleting is noticed too.
  const clear = () => { k.value = " "; k.setSelectionRange(1, 1); };
  k.addEventListener("focus", clear);
  k.addEventListener("keydown", (e) => {
    if (!b.active || e.isComposing || ["Dead", "Process", "Unidentified"].includes(e.key)) return;
    const m = mods(e), key = e.key.toLowerCase();
    if (m === 2 && key === "v") return; // becomes "paste" below
    if (["F11", "F12"].includes(e.key) || IS_MAC && e.metaKey && ["q", "w", "tab"].includes(key)) return;
    e.preventDefault();
    e.stopPropagation();
    if (m === 2 && key === "l") { b.address.focus(); return; }
    if (e.key === "F5" || m === 2 && key === "r") { tellBrowser({ do: "reload", tab: b.active }); return; }
    if (m === 1 && (e.key === "ArrowLeft" || e.key === "ArrowRight")) { tellBrowser({ do: e.key === "ArrowLeft" ? "back" : "forward", tab: b.active }); return; }
    if (IS_MAC && e.key === "Meta") return;
    if (m === 2 && (key === "c" || key === "x")) {
      tellBrowser({ do: "copy", tab: b.active });
      if (key === "x") { const cut = { key: "x", code: "KeyX", keyCode: 88 }, tab = b.active; b.cut = () => { for (const type of ["down", "up"]) tellBrowser({ do: "key", tab, type, key: cut.key, code: cut.code, vk: 88, mods: 2 }); }; }
      return;
    }
    down.add(e.code);
    press(e, "down", e.key === "Enter" ? "\r" : [...e.key].length === 1 && !(m & 2) && (!(m & 1) || IS_MAC) ? e.key : "");
  });
  k.addEventListener("keyup", (e) => { if (down.delete(e.code)) press(e, "up", ""); });
  const typed = (e) => {
    if (e.isComposing) return;
    const text = k.value.slice(1);
    if (!k.value) for (const type of ["down", "up"]) tellBrowser({ do: "key", tab: b.active, type, key: "Backspace", code: "Backspace", vk: 8 });
    else if (text === "\n") for (const type of ["down", "up"]) tellBrowser({ do: "key", tab: b.active, type, key: "Enter", code: "Enter", vk: 13, text: type === "down" ? "\r" : "" });
    else if (text) tellBrowser({ do: "text", tab: b.active, text });
    clear();
  };
  k.addEventListener("input", typed);
  k.addEventListener("compositionend", () => typed({}));
  k.addEventListener("paste", (e) => { e.preventDefault(); const text = e.clipboardData.getData("text/plain"); if (text) tellBrowser({ do: "text", tab: b.active, text }); });
}
