"use strict";
// The home screen, the windows, and "Fast installs". Uses the helpers of app.js.

/* ---- icons ---- */

// The original logos of the apps, see logos/NOTICE.txt. The others have a
// drawing of our own.
const LOGO = Object.fromEntries(["jellyfin", "plex", "immich", "homeassistant", "ollama", "open-webui", "postgres", "adminer", "filebrowser", "syncthing", "gitea", "uptime-kuma"].map((id) => [id, `logos/${id}.svg`]));
LOGO.playit = "logos/playit.png";


const DRAW = {
  monitor: "M3 5h18v11H3zM8 20h8M12 16v4M6 11h3l2-3 3 5 1.500-2H18",
  running: "M4 4h7v7H4zM13 4h7v7h-7zM4 13h7v7H4zM13 13h7v7h-7z",
  terminal: "M3 4h18v16H3zM7 9l3 3-3 3M12 15h5",
  installs: "M12 3v11M7 10l5 5 5-5M4 16v4h16v-4",
  globe: "M3 12a9 9 0 1 0 18 0a9 9 0 1 0-18 0M3 12h18M12 3c-6 5-6 13 0 18M12 3c6 5 6 13 0 18",
  bolt: "M13 3L5 13.500h6L10 21l9-11.500h-6.500z",
  plus: "M12 5v14M5 12h14",
  plug: "M8 3v5M16 3v5M5 8h14v3a7 7 0 0 1-14 0zM12 18v3",
  cube: "M12 3l8 4.500v9L12 21l-8-4.500v-9zM4 7.500l8 4.500 8-4.500M12 12v9",
  cloud: "M7 18a4 4 0 0 1-.5-8A6 6 0 0 1 18 9a4.500 4.500 0 0 1-.5 9z",
  database: "M5 6c0-4 14-4 14 0v12c0 4-14 4-14 0zM5 6c0 4 14 4 14 0M5 12c0 4 14 4 14 0",
  box: "M4 8l8-4 8 4v8l-8 4-8-4z",
};
const LOOK = {
  monitor: ["monitor", "#2370cd"], running: ["running", "#7a4fd0"], ports: ["plug", "#0f7f8f"], shortcuts: ["bolt", "#a8740a"], "shortcut-new": ["plus", "#3a3f47"], terminal: ["terminal", "#3a3f47"], browser: ["globe", "#b83a6b"], installs: ["installs", "#1f8a5b"],
  minecraft: ["cube", "#4b7f35"], "minecraft-bedrock": ["cube", "#5f6670"], cloudflared: ["cloud", "#c96a12"], 
  
  mysql: ["database", "#1d6a8c"], 
  
};
function tile(id, size) {
  const mine = tools.list.find((t) => t.id === id) || shop && shop.apps.find((a) => a.own && a.id === id), picture = LOGO[id] || mine && mine.logo && `api/own/${id}/logo`;
  if (picture) return el("span", { class: "tile logo" + (size ? " " + size : ""), "aria-hidden": "true" }, el("img", { src: picture, alt: "" }));
  if (mine || id.startsWith("own-")) { // the first letter of its name
    const s = mine || shortcutOf(id.slice(4)), name = s ? s.name : "?", colors = ["#2370cd", "#7a4fd0", "#1f8a5b", "#b83a6b", "#c2571a", "#0f7f8f"];
    const t = el("span", { class: "tile letter" + (size ? " " + size : ""), "aria-hidden": "true" }, [...name][0].toUpperCase());
    t.style.background = colors[[...name].reduce((n, c) => n + c.codePointAt(0), 0) % colors.length];
    return t;
  }
  const [draw, color] = LOOK[id] || ["box", "#555b66"];
  const t = el("span", { class: "tile" + (size ? " " + size : "") , "aria-hidden": "true" }, svg("svg", { viewBox: "0 0 24 24" }));
  t.firstChild.append(svg("path", { d: DRAW[draw] }));
  t.style.background = color;
  return t;
}

/* ---- windows ---- */

let tools = { list: [], problems: [], dir: "" }, toolsAt = 0, shop = null;
const windows = new Map(); // id → window
let top_ = 10;
const saved = (() => { try { return JSON.parse(localStorage.getItem("windows")) || {}; } catch { return {}; } })();

// Opens a window, or brings it to the front if it is open.
function openWindow(id, { title, icon, width = 900, height = 620, body, flush, buttons = [], onclose, max }) {
  let w = windows.get(id);
  if (w) { show(w); return w; }
  const n = windows.size % 6, vw = innerWidth, vh = innerHeight;
  const s = saved[id] || { w: Math.min(width, vw - 40), h: Math.min(height, vh - 90), x: Math.max(20, (vw - width) / 2) + n * 28, y: Math.max(16, (vh - height) / 2 - 30) + n * 28 };
  const box = el("section", { class: "window", role: "dialog", "aria-label": title, tabIndex: -1 });
  w = { id, title, box, onclose, hidden: false };
  const sym = (text, label, onclick, c = "") => el("button", { class: "sym " + c, onclick, title: label, "aria-label": `${label} ${title}` }, text);
  const bar = el("div", { class: "window-bar" }, tile(icon, "xs"), el("strong", {}, title), ...buttons,
    sym("–", "Minimise", () => hide(w)), sym("□", "Maximise", () => toggleMax(w), "maximise"), sym("×", "Close", () => closeWindow(id)));
  w.body = el("div", { class: "window-body" + (flush ? " flush" : "") }, body);
  const grip = el("div", { class: "grip" });
  box.append(bar, w.body, grip);
  const place = () => {
    s.w = Math.min(Math.max(s.w, 300), innerWidth); s.h = Math.min(Math.max(s.h, 200), innerHeight);
    s.x = Math.min(Math.max(s.x, 80 - s.w), innerWidth - 80); s.y = Math.min(Math.max(s.y, 0), innerHeight - 40);
    Object.assign(box.style, { left: s.x + "px", top: s.y + "px", width: s.w + "px", height: s.h + "px" });
  };
  w.place = place;
  const drag = (handle, move) => handle.addEventListener("pointerdown", (e) => {
    if (e.button || e.target.closest("button") || box.classList.contains("max") || matchMedia("(max-width: 700px)").matches) return;
    e.preventDefault();
    handle.setPointerCapture(e.pointerId);
    document.body.classList.add("moving"); // or a page inside a window takes the pointer
    const from = { ...s }, x = e.clientX, y = e.clientY;
    const go = (m) => { move(from, m.clientX - x, m.clientY - y); place(); };
    const end = () => {
      handle.removeEventListener("pointermove", go);
      document.body.classList.remove("moving");
      saved[id] = s;
      try { localStorage.setItem("windows", JSON.stringify(saved)); } catch { /* not important */ }
    };
    handle.addEventListener("pointermove", go);
    handle.addEventListener("lostpointercapture", end, { once: true });
  });
  drag(bar, (f, dx, dy) => { s.x = f.x + dx; s.y = f.y + dy; });
  drag(grip, (f, dx, dy) => { s.w = f.w + dx; s.h = f.h + dy; });
  bar.addEventListener("dblclick", (e) => { if (!e.target.closest("button")) toggleMax(w); });
  box.addEventListener("pointerdown", () => front(w));
  box.addEventListener("focusin", () => front(w));
  if (max) box.classList.add("max");
  place();
  windows.set(id, w);
  document.body.append(box);
  show(w);
  return w;
}
function toggleMax(w) { w.box.classList.toggle("max"); }
function front(w) {
  if (w.box.classList.contains("front")) return;
  for (const o of windows.values()) o.box.classList.toggle("front", o === w);
  w.box.style.zIndex = ++top_;
  taskbar();
}
function show(w) { w.box.hidden = w.hidden = false; front(w); w.box.focus({ preventScroll: true }); taskbar(); }
function next() {
  const open = [...windows.values()].filter((o) => !o.hidden).sort((a, b) => b.box.style.zIndex - a.box.style.zIndex);
  if (open.length) front(open[0]);
  taskbar();
}
function hide(w) { w.box.hidden = w.hidden = true; w.box.classList.remove("front"); next(); }
function closeWindow(id) {
  const w = windows.get(id);
  if (!w) return;
  windows.delete(id);
  if (w.onclose) w.onclose(w);
  w.box.remove();
  next();
}
function closeAllWindows() { for (const id of [...windows.keys()]) closeWindow(id); }
function taskbar() {
  const bar = $("taskbar");
  bar.hidden = !windows.size;
  document.body.classList.toggle("has-windows", windows.size > 0);
  bar.style.zIndex = top_ + 1;
  bar.replaceChildren(...[...windows.values()].map((w) => {
    const on = !w.hidden && w.box.classList.contains("front");
    return el("button", { "aria-pressed": String(on), onclick: () => (on ? hide(w) : show(w)) }, tile(w.id.replace(/^(page|app|out|edit):/, ""), "xs"), w.title);
  }));
  document.documentElement.style.setProperty("--bar", bar.hidden ? "0px" : bar.offsetHeight + (matchMedia("(max-width: 700px)").matches ? 0 : 20) + "px");
}
addEventListener("resize", () => { for (const w of windows.values()) w.place(); taskbar(); });
// A click into the page of an app does not reach us, but the focus moves there.
addEventListener("blur", () => setTimeout(() => {
  const f = document.activeElement;
  if (f && f.tagName === "IFRAME") for (const w of windows.values()) if (w.box.contains(f)) front(w);
}));

/* ---- home ---- */

const BUILTIN = {
  monitor: { title: "System monitor", width: 1000, height: 700 },
  running: { title: "Running apps", width: 1240, height: 640 },
  ports: { title: "IDs and ports", width: 520, height: 560 },
  browser: { title: "Browser", width: 1160, height: 760, flush: true }, // see browser.js
  terminal: { title: "Terminal", width: 860, height: 540, flush: true, start: () => startTerminal(), end: () => closeTerminal() },
  shortcuts: { title: "Shortcuts", width: 760, height: 560, start: () => renderShortcuts() },
  installs: { title: "Fast installs", width: 1000, height: 680, start: () => renderShop(true) },
};
function openBuiltin(id) {
  const b = BUILTIN[id], part = $("part-" + id), fresh = !windows.has(id);
  openWindow(id, { ...b, icon: id, body: part, onclose: () => { if (b.end) b.end(); $("parts").append(part); } });
  if (fresh && b.start) b.start();
}

function icon(id, name, onclick, extra) {
  return el("button", { class: "icon", data: { id }, onclick }, tile(id), el("span", {}, name), extra);
}
function widget(id, name, value, share, text) {
  const v = Math.min(share, 100), level = share >= 95 ? " crit" : share >= 80 ? " warn" : "", bar = el("i");
  bar.style.width = v + "%";
  return el("button", { class: "widget", data: { id }, onclick: () => openBuiltin("monitor"), title: "Open the system monitor" },
    el("div", { class: "muted" }, name), el("div", { class: "value" }, (level ? "⚠ " : "") + value), el("div", { class: "meter" + level }, bar), el("p", { class: "muted small", title: text }, text));
}
function renderHome() {
  const s = state, m = s.memory, gpus = (s.gpus || []).filter((g) => g.utilization !== null);
  const ram = m.total ? (m.used / m.total) * 100 : 0;
  const list = [widget("cpu", "CPU", pct(s.cpu.total), s.cpu.total, `${s.host.cores} cores`), widget("mem", "RAM", pct(ram), ram, `${bytes(m.used)} of ${bytes(m.total)}`)];
  if (gpus.length) { const g = gpus.reduce((a, b) => (b.utilization > a.utilization ? b : a)); list.push(widget("gpu", "GPU", pct(g.utilization), g.utilization, g.name)); }
  replaceRows($("widgets"), list);
  const icons = Object.keys(BUILTIN).filter((id) => (id !== "terminal" || s.settings.terminal) && (id !== "installs" || s.settings.installs) && (id !== "browser" || s.settings.browser) && (id !== "shortcuts" || s.settings.shortcuts)).map((id) => icon(id, BUILTIN[id].title, () => openBuiltin(id)));
  for (const a of installed()) icons.push(icon(a.id, a.name, () => openApp(a.id), stateOf(a)));
  for (const t of tools.list) icons.push(icon(t.id, t.name, () => openPage(t, `tools/${t.id}/open`, null)));
  for (const c of shortcuts) icons.push(icon("own-" + c.id, c.name, () => clickShortcut(c.id), runState(c)));
  if (s.settings.shortcuts) icons.push(icon("shortcut-new", "New shortcut", () => editShortcut()));
  replaceRows($("icons"), icons);
}

/* ---- the user's own tools ---- */

const GUIDE = "https://github.com/guyka2212/server-dashboard/blob/main/HOWTOMAKEYOUROWNAPPS.md";
async function refreshTools() {
  if (!state.settings.own_apps || Date.now() - toolsAt < 4000) return;
  toolsAt = Date.now();
  let r;
  try { r = await api("GET", "tools"); } catch { return; }
  tools = { list: r.tools, problems: r.problems, dir: r.dir };
  renderHome();
  renderShop();
}

/* ---- fast installs ---- */

let shopAt = 0, shopBusy = false;
const appOf = (id) => shop && shop.apps.find((a) => a.id === id);
const installed = () => (shop ? shop.apps.filter((a) => a.installed || a.action) : []);
const STATE = { running: "Running", starting: "Starting", stopped: "Stopped", broken: "Problem" };
const stateOf = (a) => el("span", { class: "state " + (a.action ? "working" : a.state) }, a.action ? a.action + "…" : STATE[a.state]);

async function refreshInstalls(now) {
  if (!state.settings.installs || shopBusy) return;
  const working = shop && (shop.action || shop.apps.some((a) => a.action));
  if (!now && Date.now() - shopAt < (working ? 900 : 5000)) return;
  shopBusy = true;
  try {
    shop = await api("GET", "installs");
    shopAt = Date.now();
    renderHome();
    renderShop();
    for (const a of shop.apps) if (windows.has("app:" + a.id)) renderManage(a);
  } catch { /* the page already says when the server does not answer */ } finally { shopBusy = false; }
}
// Sends a request and shows a mistake in the given place.
async function act(box, method, path, body) {
  if (box) box.textContent = "";
  try {
    const r = await api(method, "installs/" + path, body);
    shopBusy = false;
    await refreshInstalls(true);
    return r;
  } catch (e) { if (box) box.textContent = e.message; else alert(e.message); return null; }
}

let shopSearch = "", shopKind = "All";
function renderShop(force) {
  const box = $("part-installs");
  if (!windows.has("installs")) return;
  if (!shop) { box.replaceChildren(el("p", { class: "muted" }, "Loading…")); return; }
  if (!box.querySelector(".shop") || force) {
    const kinds = ["All", ...new Set(shop.apps.map((a) => a.category))];
    const search = el("input", { type: "search", placeholder: "Search apps", "aria-label": "Search apps", value: shopSearch, oninput: () => { shopSearch = search.value; renderShop(); } });
    const kind = el("select", { "aria-label": "Category", onchange: () => { shopKind = kind.value; renderShop(); } }, ...kinds.map((k) => el("option", { selected: k === shopKind }, k)));
    kind.style.width = "auto";
    box.replaceChildren(el("div", { class: "stack" }, el("div", { class: "docker" }), el("div", { class: "problems stack" }), el("div", { class: "filters" }, search, kind), el("div", { class: "shop" }),
      state.settings.own_apps ? el("p", { class: "muted small" }, "You can add apps of your own here. ", el("a", { href: GUIDE, target: "_blank", rel: "noreferrer" }, "How to make your own apps")) : null));
  }
  const wrong = box.querySelector(".problems");
  wrong.hidden = !tools.problems.length;
  replaceRows(wrong, tools.problems.map((p) => el("p", { class: "notice" }, el("strong", {}, `Your app ${p.id || tools.dir} has a mistake. `), p.text)));
  const d = shop.docker, note = box.querySelector(".docker");
  note.hidden = d.ok;
  if (!d.ok) {
    const error = el("p", { class: "error", role: "alert" }, shop.error || "");
    note.replaceChildren(el("div", { class: "notice stack" }, el("p", {}, d.reason),
      shop.action ? el("p", { role: "status" }, shop.step + "…") : d.can_install ? el("div", { class: "buttons" },
        el("button", { class: "primary", onclick: () => act(error, "POST", "docker") }, "Install Docker"), el("span", { class: "muted small" }, "Runs Docker’s official installer from get.docker.com.")) : null, error));
  }
  const q = shopSearch.trim().toLowerCase();
  const list = shop.apps.filter((a) => (shopKind === "All" || a.category === shopKind) && (!q || `${a.name} ${a.text} ${a.category} ${a.id}`.toLowerCase().includes(q)));
  replaceRows(box.querySelector(".shop"), list.length ? list.map((a) => el("article", { class: "card shop-card", data: { id: a.id } }, tile(a.id, "s"), el("strong", {}, a.name),
    a.installed || a.action ? stateOf(a) : el("span", { class: "muted small" }, a.category), el("p", { class: "muted small" }, a.text),
    a.error ? el("p", { class: "error small" }, a.error) : null,
    el("div", { class: "buttons" }, a.installed ? el("button", { onclick: () => openApp(a.id) }, "Open") : null,
      el("button", { class: a.installed ? "" : "primary", disabled: !d.ok && !a.installed, onclick: () => openManage(a.id), "aria-label": `${a.installed ? "Settings of" : "Install"} ${a.name}` }, a.installed ? "Settings" : a.action ? "Show" : "Install")))) :
    [el("p", { class: "muted" }, "Nothing matches your search.")]);
}

function openApp(id) {
  const a = appOf(id);
  if (a.installed && a.has_page && a.state !== "stopped" && !a.action) openPage(a); else openManage(id);
}

// The address of a port of this server, as this browser can reach it.
const CODESPACE = /^(.+)-\d+(\.(?:app\.github\.dev|githubpreview\.dev))$/;
function addressOf(port, secure) {
  const c = location.hostname.match(CODESPACE);
  return c ? `https://${c[1]}-${port}${c[2]}` : `${secure ? "https" : "http"}://${location.hostname}:${port}`;
}
async function pageAddress(path) { const r = await api("POST", path); return addressOf(r.port, r.secure) + r.path; }
function pageTab(path) {
  const t = open("", "_blank"); // during the click, or the browser blocks it
  pageAddress(path).then((u) => { if (t) { t.opener = null; t.location = u; } else location = u; }, (e) => { if (t) t.close(); alert(e.message); });
}
// The same for the names that the built-in browser uses for apps.
function pageInTab(app) { pageTab(app.startsWith("shortcut-") ? `shortcuts/${app.slice(9)}/open` : tools.list.some((t) => t.id === app) ? `tools/${app}/open` : `installs/${app}/open`); }
async function openPage(a, path = `installs/${a.id}/open`, settings = () => openManage(a.id)) {
  const id = "page:" + a.id;
  if (windows.has(id)) { show(windows.get(id)); return; }
  const go = () => pageAddress(path), tab = () => pageTab(path);
  let r;
  const separate = CODESPACE.test(location.hostname) || location.protocol === "https:" && !state.settings.secure;
  if (separate) { // browsers do not show these pages inside another one
    if (state.settings.browser_ready) browse({ app: path.startsWith("shortcuts/") ? "shortcut-" + path.split("/")[1] : a.id }); else tab();
    return;
  }
  try { r = await go(); } catch (e) { alert(e.message); return; }
  const frame = el("iframe", { title: a.name, allow: "fullscreen; clipboard-write; autoplay", src: r });
  const tip = location.protocol === "https:" && state.settings.self_signed ? "Is the window empty? Open the app in a new tab once and accept the certificate there." : "Open in a new tab";
  openWindow(id, { title: a.name, icon: a.id, width: 1100, height: 720, body: frame, flush: true,
    buttons: [el("button", { onclick: tab, title: tip }, "New tab"), ...(settings ? [el("button", { onclick: settings }, path.startsWith("shortcuts") ? "Output" : "Settings")] : [])] });
}

function openManage(id) {
  const a = appOf(id);
  const w = openWindow("app:" + id, { title: a.installed && a.has_page ? `${a.name} settings` : a.name, icon: id, width: 680, height: 680, body: el("div", { class: "stack" }),
    onclose: (x) => clearInterval(x.timer) });
  if (!w.shape) renderManage(a);
}

function row(name, ...value) { return [el("dt", {}, name), el("dd", {}, ...value)]; }

function renderManage(a) {
  const w = windows.get("app:" + a.id), box = w.body.firstElementChild;
  // Build it again only when something else is on it, so typing is not lost.
  const shape = JSON.stringify([a.installed, !!a.action, a.chosen, a.values, a.is_public, a.changed, a.own && [a.fields, a.ports, a.note]]);
  if (w.shape !== shape) {
    w.shape = shape;
    clearInterval(w.timer);
    w.stateBox = el("div");
    w.message = el("p", { class: "error", role: "alert" });
    w.buttons = el("div", { class: "buttons" });
    const parts = [el("div", { class: "app-head" }, tile(a.id), el("div", {}, el("h2", {}, a.name), el("p", { class: "muted" }, a.text), a.site ? el("a", { href: a.site, target: "_blank", rel: "noreferrer", class: "small" }, "Website") : null)),
      w.stateBox, w.message];
    if (a.installed) parts.push(w.buttons);
    if (a.changed) parts.push(el("p", { class: "card" }, "The app.json of this app has changed since you installed it. Click Update to use the new one."));
    if (a.note) parts.push(el("p", { class: "card" }, a.note));
    if (a.installed) parts.push(facts(a, w), logs(a, w));
    if (!a.action) parts.push(a.installed ? el("details", { class: "card" }, el("summary", {}, "Change settings"), form(a)) : form(a));
    box.replaceChildren(...parts);
  }
  w.stateBox.replaceChildren(a.action ? el("p", { role: "status" }, stateOf({ action: a.action }), el("div", { class: "muted" }, a.step + "…")) :
    a.installed ? el("p", {}, stateOf(a), " ", el("span", { class: "muted small" }, a.detail || "")) : "");
  w.message.textContent = a.action ? "" : a.error || w.message.textContent;
  if (a.installed) {
    const run = (what, text, c) => el("button", { class: c || "", disabled: !!a.action, onclick: () => act(w.message, "POST", a.id + "/run", { what }) }, text);
    replaceRows(w.buttons, a.state === "stopped" ? [run("start", "Start", "primary")] : [
      a.has_page ? el("button", { class: "primary", disabled: !!a.action, onclick: () => openPage(a) }, "Open") : null, run("stop", "Stop"), run("restart", "Restart")].filter(Boolean));
    w.buttons.append(run("update", "Update"), el("span", { class: "spacer" }), el("button", { disabled: !!a.action, onclick: () => askRemove(a) }, "Uninstall"));
  }
}

function facts(a, w) {
  const out = [];
  const local = /^(localhost|127\..*|\[::1\])$/.test(location.hostname) || CODESPACE.test(location.hostname);
  const host = !a.is_public ? "127.0.0.1" : local ? "address of this server" : location.hostname;
  for (const p of a.ports.filter((x) => a.chosen[x.key])) out.push(...row(p.label, `${host}:${a.chosen[p.key]}${p.proto === "udp" ? " (UDP)" : ""}`));
  if (a.ports.length) out.push(...row("Reachable", a.is_public ? "from other devices" : a.has_page ? "through ServerDash, and by programs on this server" : "only by programs on this server"));
  for (const f of a.fields.filter((x) => x.type === "password")) {
    const show_ = el("button", { onclick: async () => {
      try { show_.replaceWith(el("code", {}, (await api("GET", `installs/${a.id}/secrets`))[f.key] || "–")); } catch (e) { w.message.textContent = e.message; }
    } }, "Show");
    out.push(...row(f.label, show_));
  }
  out.push(...row("Its files", el("code", {}, a.folder)));
  if (a.media) out.push(...row("Media folder", el("code", {}, a.media)));
  return el("dl", { class: "facts card" }, ...out);
}

function logs(a, w) {
  const log = el("pre", { tabIndex: 0 }), answer = el("pre", { hidden: true, tabIndex: 0, role: "log" });
  const fill = (box, text) => {
    if (box.textContent === text) return;
    const end = box.scrollHeight - box.scrollTop - box.clientHeight < 30;
    box.textContent = text;
    if (end) box.scrollTop = box.scrollHeight;
  };
  let busy = false;
  const load = async () => {
    if (busy || w.hidden || document.hidden) return;
    busy = true;
    try {
      const r = await api("GET", `installs/${a.id}/logs`);
      fill(log, r.logs.trim() || "Nothing yet.");
      answer.hidden = !r.answer;
      fill(answer, r.answer.trimEnd() + (r.busy ? "\n…" : ""));
    } catch { /* tried again */ } finally { busy = false; }
  };
  load();
  w.timer = setInterval(load, 2000);
  const parts = [];
  if (a.console) {
    const line = el("input", { "aria-label": "Command", placeholder: a.hint, autocomplete: "off", autocapitalize: "none", spellcheck: false });
    parts.push(el("h2", {}, "Commands"), answer, el("form", { class: "console", onsubmit: async (e) => {
      e.preventDefault();
      w.message.textContent = "";
      try { await api("POST", `installs/${a.id}/command`, { line: line.value }); line.value = ""; load(); } catch (x) { w.message.textContent = x.message; }
    } }, line, el("button", {}, "Send")));
  }
  return el("div", { class: "stack" }, ...(parts.length ? [el("section", { class: "stack" }, ...parts)] : []), el("section", { class: "stack" }, el("h2", {}, "Log"), log));
}

function form(a) {
  const inputs = {}, ports = {}, error = el("p", { class: "error", role: "alert" }), rows = [];
  for (const f of a.fields) {
    if (a.installed && f.fixed) continue;
    const id = `f-${a.id}-${f.key}`, value = a.installed && f.type !== "password" ? a.values[f.key] ?? f.default : f.default;
    if (f.type === "check") {
      inputs[f.key] = el("input", { type: "checkbox", id, checked: value === "true" });
      rows.push(el("label", { class: "check" }, inputs[f.key], el("span", {}, f.label, f.agree ? " (" : null, f.agree ? el("a", { href: f.agree, target: "_blank", rel: "noreferrer" }, "read it") : null, f.agree ? ")" : null)));
      continue;
    }
    inputs[f.key] = f.type === "select" ? el("select", { id }, ...f.options.map((o) => el("option", { value: o, selected: o === value }, o[0] + o.slice(1).toLowerCase()))) :
      el("input", { id, type: f.type, value: value || "", autocomplete: f.type === "password" ? "new-password" : "off", spellcheck: false, required: !!f.required && !(a.installed && f.type === "password") });
    rows.push(el("label", { htmlFor: id }, f.label), inputs[f.key]);
    const hint = a.installed && f.type === "password" ? "Empty = keep the current one." : f.hint;
    if (hint) rows.push(el("p", { class: "hint" }, hint));
  }
  for (const p of a.ports) {
    const id = `p-${a.id}-${p.key}`;
    ports[p.key] = el("input", { id, type: "number", min: 1, max: 65535, required: true, value: a.installed && a.chosen[p.key] || p.default });
    rows.push(el("label", { htmlFor: id }, p.label + (p.proto === "udp" ? " (UDP)" : "")), ports[p.key]);
  }
  const open_ = el("input", { type: "checkbox", checked: a.installed ? a.is_public : a.public });
  if (a.ports.length) {
    rows.push(el("label", { class: "check" }, open_, el("span", {}, "Let other devices connect directly")),
      el("p", { class: "hint" }, (a.has_page ? "Not needed for the window in ServerDash; phone and TV apps do need it. " : "") + "Docker opens the port even if a firewall such as ufw is on."));
    if (!a.installed) {
      const start = Object.fromEntries(a.ports.map((p) => [p.key, ports[p.key].value]));
      api("GET", `installs/${a.id}/ports`).then((free) => { for (const k in free) if (ports[k].value === start[k]) ports[k].value = free[k]; }, () => {});
    }
  }
  const ok = el("button", { class: "primary", disabled: !shop.docker.ok }, a.installed ? "Save and restart" : "Install");
  return el("form", { class: "settings", onsubmit: async (e) => {
    e.preventDefault();
    ok.disabled = true;
    const values = Object.fromEntries(Object.entries(inputs).map(([k, i]) => [k, i.type === "checkbox" ? String(i.checked) : i.value]));
    await act(error, "PUT", a.id, { values, ports: Object.fromEntries(Object.entries(ports).map(([k, i]) => [k, Number(i.value)])), public: open_.checked });
    ok.disabled = false;
  } }, ...rows, error, el("div", { class: "buttons" }, ok));
}

/* ---- shortcuts ---- */

let shortcuts = [], shortcutsAt = 0, sshName = "";
const shortcutOf = (id) => shortcuts.find((s) => s.id === id);
const ended = (s) => (s.code === undefined ? "Not running" : s.code === 0 ? "Finished" : "Stopped");
const runState = (s) => el("span", { class: "state " + (s.running ? "running" : "stopped") }, s.running ? "Running" : ended(s));

async function refreshShortcuts(now) {
  if (!state.settings.shortcuts || !now && Date.now() - shortcutsAt < 3000) return;
  shortcutsAt = Date.now();
  try { shortcuts = await api("GET", "shortcuts"); } catch { return; }
  renderHome();
  renderShortcuts();
}
async function shortcutAct(method, path) {
  try { await api(method, "shortcuts/" + path); await refreshShortcuts(true); return true; } catch (e) { alert(e.message); return false; }
}
const openShortcutPage = (s) => openPage({ id: "own-" + s.id, name: s.name }, `shortcuts/${s.id}/open`, () => openOutput(s.id));

// One click runs the commands. If they already run, it shows the web page or the output.
async function clickShortcut(id) {
  const s = shortcutOf(id);
  if (s.running && s.port) { openShortcutPage(s); return; }
  if (!s.running && !await shortcutAct("POST", id + "/start")) return;
  openOutput(id);
}

function openOutput(id) {
  const s = shortcutOf(id), log = el("pre", { tabIndex: 0, role: "log" }), head = el("div", { class: "buttons" });
  log.style.maxHeight = "none";
  let busy = false;
  const load = async () => {
    const c = shortcutOf(id);
    if (!c) { closeWindow("out:own-" + id); return; }
    replaceRows(head, [runState(c), el("span", { class: "spacer" }),
      c.running && c.port ? el("button", { class: "primary", onclick: () => openShortcutPage(c) }, "Open page") : null,
      c.running ? el("button", { onclick: async () => { await shortcutAct("POST", id + "/stop"); load(); } }, "Stop") : el("button", { class: "primary", onclick: async () => { await shortcutAct("POST", id + "/start"); load(); } }, "Run again")].filter(Boolean));
    if (busy) return;
    busy = true;
    try {
      const text = (await api("GET", `shortcuts/${id}/output`)).output.trimEnd() || (c.running ? "Nothing printed yet." : "It printed nothing."), box = w.body;
      if (log.textContent !== text) {
        const end = box.scrollHeight - box.scrollTop - box.clientHeight < 40;
        log.textContent = text;
        if (end) box.scrollTop = box.scrollHeight;
      }
    } catch { /* tried again */ } finally { busy = false; }
  };
  const w = openWindow("out:own-" + id, { title: s.name, icon: "own-" + id, width: 720, height: 480, body: el("div", { class: "stack" }, head, log), onclose: (x) => clearInterval(x.timer) });
  if (w.timer) return;
  w.timer = setInterval(() => { if (!w.hidden && !document.hidden) load(); }, 1500);
  load();
}

function renderShortcuts() {
  if (!windows.has("shortcuts")) return;
  const rows = shortcuts.map((s) => el("article", { class: "card app-head", data: { id: s.id } }, tile("own-" + s.id, "s"),
    el("div", {}, el("strong", {}, s.name), " ", runState(s), el("p", { class: "muted small" }, `Runs as ${s.user}${s.port ? ` · page on port ${s.port}` : ""}`), el("code", { class: "small" }, s.commands.split("\n").join(" ; ").slice(0, 120))),
    el("div", { class: "buttons" },
      s.running ? el("button", { onclick: () => shortcutAct("POST", s.id + "/stop") }, "Stop") : el("button", { class: "primary", onclick: () => clickShortcut(s.id) }, "Run"),
      el("button", { onclick: () => openOutput(s.id) }, "Output"), el("button", { onclick: () => editShortcut(s) }, "Edit"),
      el("button", { onclick: () => { if (confirm(`Delete the shortcut “${s.name}”?${s.running ? " It is stopped first." : ""} Your files stay.`)) shortcutAct("DELETE", s.id); } }, "Delete"))));
  const box = $("part-shortcuts");
  if (!box.firstChild) {
    box.append(el("div", { class: "stack" }, el("div", { class: "buttons" }, el("button", { class: "primary", onclick: () => editShortcut() }, "New shortcut"),
      el("span", { class: "muted small" }, "An icon that runs your own commands.")), el("div", { class: "stack list" })));
  }
  replaceRows(box.querySelector(".list"), rows.length ? rows : [el("p", { class: "muted" }, "There are no shortcuts yet.")]);
}

function editShortcut(s) {
  const id = "edit:" + (s ? "own-" + s.id : "shortcut-new"), title = s ? `Edit ${s.name}` : "New shortcut";
  if (windows.has(id)) { show(windows.get(id)); return; }
  const as = state.settings.shortcuts_user, error = el("p", { class: "error", role: "alert" });
  const field = (label, props, hint, tag = "input") => {
    const i = el(tag, { id: `${id}-${label}`, autocomplete: "off", spellcheck: false, ...props });
    return [i, [el("label", { htmlFor: i.id }, label), i, hint ? el("p", { class: "hint" }, hint) : null]];
  };
  const [name, a] = field("Name", { maxLength: 30, required: true, value: s ? s.name : "", placeholder: "Project 1" });
  const [commands, b] = field("Commands", { rows: 5, required: true, value: s ? s.commands : "", placeholder: "cd /home/guy/project1\nnpm start" }, "One on each line. If one fails, the ones after it do not run.", "textarea");
  const [port, c] = field("Port of its web page (optional)", { type: "number", min: 1, max: 65535, value: s && s.port ? s.port : "", placeholder: "3000" }, "If the commands start a website, its page opens in a window.");
  const [user, d] = field("Username on the server", { required: true, autocapitalize: "none", value: s ? s.user : sshName });
  const [password, e_] = field("Password on the server", { type: "password", required: true, autocomplete: "new-password" });
  const [ssh, f] = field("SSH port", { type: "number", min: 1, max: 65535, required: true, value: state.settings.ssh_port });
  let trust = "";
  const ok = el("button", { class: "primary" }, "Save");
  const form_ = el("form", { class: "settings", oninput: () => { trust = ""; ok.textContent = "Save"; }, onsubmit: async (ev) => {
    ev.preventDefault();
    ok.disabled = true;
    error.textContent = "";
    const body = { id: s ? s.id : "", name: name.value, commands: commands.value, port: Number(port.value) || 0 };
    if (!as) Object.assign(body, { username: user.value.trim(), password: password.value, ssh_port: Number(ssh.value), trust });
    try {
      await api("POST", "shortcuts", body);
      sshName = user.value.trim();
      closeWindow(id);
      refreshShortcuts(true);
    } catch (x) {
      trust = x.fingerprint || "";
      error.textContent = x.message + (trust ? ` New key: ${trust}` : "");
      ok.textContent = trust ? "Trust the new key and save" : "Save";
    } finally { ok.disabled = false; }
  } }, ...a, ...b, ...c, ...(as ? [el("p", { class: "hint" }, `The commands run as ${as}.`)] :
    [el("fieldset", {}, el("legend", {}, "Your account on the server"), el("p", { class: "hint" }, "The one you use for SSH, not your ServerDash user. The commands run as this account. The password is only checked, not saved."), ...d.filter(Boolean), ...e_.filter(Boolean), ...f.filter(Boolean))]),
    error, el("div", { class: "buttons" }, ok));
  openWindow(id, { title, icon: s ? "own-" + s.id : "shortcut-new", width: 560, height: 690, body: form_ });
  name.focus();
}

let removing = null;
function askRemove(a) {
  removing = a;
  $("remove-title").textContent = `Uninstall ${a.name}?`;
  $("remove-files").checked = false;
  $("remove-hint").textContent = `Without this, everything in ${a.folder} is kept and used again if you install the app again.` + (a.media ? " The media folder is never deleted." : "");
  $("remove-error").textContent = "";
  $("remove-ok").textContent = "Uninstall";
  $("remove-dialog").showModal();
}
$("remove-files").addEventListener("change", () => { $("remove-ok").textContent = $("remove-files").checked ? "Uninstall and delete files" : "Uninstall"; });
$("remove-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  if (await act($("remove-error"), "POST", removing.id + "/remove", { files: $("remove-files").checked })) {
    $("remove-dialog").close();
    closeWindow("page:" + removing.id);
  }
});

refresh();
