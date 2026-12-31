"use strict";
// Names of programs come from the server's processes and are not trusted, so
// everything below builds elements and never parses HTML.
const $ = (id) => document.getElementById(id);
const SVG = "http://www.w3.org/2000/svg";
const MB = 1024 * 1024;

function el(tag, props = {}, ...children) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (k === "class") e.className = v;
    else if (k === "data") Object.assign(e.dataset, v);
    else if (k.startsWith("aria-") || k === "role") e.setAttribute(k, v);
    else e[k] = v;
  }
  e.append(...children.filter((c) => c !== null && c !== undefined));
  return e;
}
function svg(tag, attrs = {}, text) {
  const e = document.createElementNS(SVG, tag);
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
  if (text !== undefined) e.textContent = text;
  return e;
}
const pct = (v) => (v > 0 && v < 9.95 ? v.toFixed(1) : Math.round(v)) + "%";
function bytes(v) {
  const units = ["B", "KB", "MB", "GB", "TB", "PB"];
  let i = 0;
  while (v >= 1024 && i < units.length - 1) { v /= 1024; i++; }
  return (v < 10 && i > 2 ? v.toFixed(1) : Math.round(v)) + " " + units[i];
}
function duration(s) {
  const d = Math.floor(s / 86400), h = Math.floor(s / 3600) % 24, m = Math.floor(s / 60) % 60;
  return d ? `${d} d ${h} h` : h ? `${h} h ${m} min` : `${m} min`;
}
const clock = (t) => new Date(t).toLocaleTimeString();

let state = null, timer = 0, showAll = false, sortKey = "cpu", sortUp = false, editing = null, editingGPU = null;

async function api(method, path, body) {
  const r = await fetch("api/" + path, {
    method, credentials: "same-origin",
    headers: body ? { "Content-Type": "application/json" } : {},
    body: body ? JSON.stringify(body) : undefined,
  });
  const data = await r.json().catch(() => ({}));
  if (r.ok) return data;
  if (r.status === 401 && path !== "login") signedOut();
  throw Object.assign(new Error(data.error || `The server answered with error ${r.status}.`), { status: r.status, confirm: data.confirm, fingerprint: data.fingerprint });
}

// Opens a live connection. The ticket proves that it comes from this page.
async function openSocket(path) {
  const { ticket } = await api("POST", "socket");
  const ws = new WebSocket(new URL(`api/${path}?ticket=${ticket}`, location.href).href.replace(/^http/, "ws"));
  ws.binaryType = "arraybuffer";
  return ws;
}

function signedOut() {
  clearTimeout(timer);
  document.querySelectorAll("dialog[open]").forEach((d) => d.close());
  closeAllWindows();
  $("dash").hidden = true;
  $("login").hidden = false;
  $("username").focus();
}

// Each refresh cancels the one before, so there is only ever one chain.
let round = 0;
async function refresh() {
  clearTimeout(timer);
  const mine = ++round;
  try {
    const s = await api("GET", "state");
    if (mine !== round) return;
    // After an update this page is the old one.
    if (state && state.settings.version !== s.settings.version) return location.reload();
    state = s;
    $("offline").hidden = true;
    $("login").hidden = true;
    $("dash").hidden = false;
    render();
    refreshInstalls();
    refreshShortcuts();
    refreshTools();
  } catch (e) {
    if (mine !== round || e.status === 401) return;
    if (e.status !== 503) $("offline").hidden = false;
    if (state === null && $("login").hidden) $("dash").hidden = false;
  }
  timer = setTimeout(refresh, Math.max(document.hidden ? 10000 : 1000, state ? state.settings.refresh_seconds * 1000 : 1000));
}

/* ---- usage ---- */

function meter(label, value, text) {
  const v = Math.min(Math.max(value, 0), 100);
  const bar = el("i");
  bar.style.width = v + "%";
  const level = v >= 95 ? " crit" : v >= 80 ? " warn" : "";
  return el("div", {},
    el("div", { class: "meter-row" }, el("span", {}, label), el("span", {}, (level ? "⚠ " : "") + (text || pct(value)))),
    el("div", { class: "meter" + level, role: "meter", "aria-label": label, "aria-valuemin": "0", "aria-valuemax": "100", "aria-valuenow": String(Math.round(v)) }, bar));
}

// Swaps the content without losing the keyboard focus or a click in progress.
function replaceRows(box, rows, force) {
  if (!force && box.matches(":active")) return;
  const old = document.activeElement, row = box.contains(old) ? old.closest("[data-id]") : null;
  const at = row ? [...row.querySelectorAll("button")].indexOf(old) : -1, id = row && row.dataset.id;
  box.replaceChildren(...rows);
  const next = row && rows.find((r) => r.dataset.id === id);
  if (next) next.querySelectorAll("button")[at]?.focus({ preventScroll: true });
}

class Chart {
  constructor(card, title, key) {
    this.key = key;
    this.points = [];
    this.value = el("p", { class: "value" });
    this.sub = el("p", { class: "muted small" });
    this.svg = svg("svg", { role: "img", "aria-label": `${title} over time`, tabindex: "0" });
    this.tip = el("div", { class: "tip", hidden: true });
    this.plot = el("div", { class: "plot" }, this.svg, this.tip);
    this.body = el("tbody");
    this.table = el("details", {}, el("summary", {}, "Show as table"),
      el("div", {}, el("table", {}, el("thead", {}, el("tr", {}, el("th", {}, "Time"), el("th", {}, title))), this.body)));
    card.replaceChildren(el("h2", {}, title), this.value, this.sub, this.plot, this.table);
    this.hover = null;
    this.svg.addEventListener("pointermove", (e) => {
      const r = this.svg.getBoundingClientRect();
      this.point((e.clientX - r.left - 34) / Math.max(r.width - 40, 1));
    });
    this.svg.addEventListener("pointerleave", () => { this.hover = null; this.draw(); });
    this.svg.addEventListener("blur", () => { this.hover = null; this.draw(); });
    this.svg.addEventListener("keydown", (e) => {
      const d = { ArrowLeft: -1, ArrowRight: 1 }[e.key];
      if (!d || !this.points.length) return;
      e.preventDefault();
      const last = this.points.length - 1;
      const i = this.hover === null ? last : this.points.findIndex((p) => p.t === this.hover) + d;
      this.hover = this.points[Math.min(Math.max(i, 0), last)].t;
      this.draw();
    });
    this.table.addEventListener("toggle", () => this.fillTable());
    new ResizeObserver(() => this.draw()).observe(this.plot);
  }
  point(f) {
    if (!this.points.length) return;
    const t = this.t0 + Math.min(Math.max(f, 0), 1) * (this.t1 - this.t0);
    this.hover = this.points.reduce((a, b) => (Math.abs(b.t - t) < Math.abs(a.t - t) ? b : a)).t;
    this.draw();
  }
  set(value, sub, history) {
    this.value.textContent = value;
    this.sub.textContent = sub;
    this.points = history.filter((p) => p[this.key] !== null);
    this.plot.hidden = this.table.hidden = !this.points.length;
    this.draw();
    this.fillTable();
  }
  fillTable() {
    if (!this.table.open) return;
    this.body.replaceChildren(...this.points.slice().reverse().map((p) =>
      el("tr", {}, el("td", { class: "num" }, clock(p.t)), el("td", { class: "num" }, pct(p[this.key])))));
  }
  draw() {
    const w = this.svg.clientWidth, h = 120, left = 34, right = w - 6, top = 6, bottom = h - 18;
    if (!w || !this.points.length) return;
    this.t1 = this.points[this.points.length - 1].t;
    this.t0 = this.t1 - state.settings.history_minutes * 60000;
    const x = (t) => left + ((t - this.t0) / (this.t1 - this.t0)) * (right - left);
    const y = (v) => bottom - (Math.min(v, 100) / 100) * (bottom - top);
    const out = [];
    for (const v of [0, 50, 100]) {
      out.push(svg("line", { class: "gridline", x1: left, x2: right, y1: y(v), y2: y(v) }),
        svg("text", { x: left - 6, y: y(v) + 4, "text-anchor": "end" }, v + "%"));
    }
    out.push(svg("text", { x: left, y: h - 2 }, `${state.settings.history_minutes} min ago`), svg("text", { x: right, y: h - 2, "text-anchor": "end" }, "now"));
    const pts = this.points.filter((p) => p.t >= this.t0);
    const line = pts.map((p, i) => `${i ? "L" : "M"}${x(p.t).toFixed(1)} ${y(p[this.key]).toFixed(1)}`).join("");
    const end = pts[pts.length - 1];
    out.push(svg("path", { class: "area", d: `${line}L${x(end.t)} ${bottom}L${x(pts[0].t)} ${bottom}Z` }), svg("path", { class: "line", d: line }));
    const at = pts.find((p) => p.t === this.hover) || null;
    if (at) out.push(svg("line", { class: "cross", x1: x(at.t), x2: x(at.t), y1: top, y2: bottom }));
    const dot = at || end;
    out.push(svg("circle", { class: "dot", cx: x(dot.t), cy: y(dot[this.key]), r: 4 }));
    this.svg.setAttribute("viewBox", `0 0 ${w} ${h}`);
    this.svg.replaceChildren(...out);
    this.tip.hidden = !at;
    if (at) {
      this.tip.textContent = `${clock(at.t)}  ${pct(at[this.key])}`;
      const px = x(at.t), tw = this.tip.offsetWidth;
      this.tip.style.left = (px + 10 + tw > w ? px - 10 - tw : px + 10) + "px";
    }
  }
}
const charts = {
  cpu: new Chart($("cpu-card"), "CPU, all cores together", "cpu"),
  mem: new Chart($("mem-card"), "RAM", "mem"),
  gpu: new Chart($("gpu-card"), "GPU", "gpu"),
};

function render() {
  const s = state, h = s.host;
  const name = s.settings.title;
  document.title = `${name === "ServerDash" ? h.name : name} · ServerDash`;
  $("host").textContent = name;
  $("host-info").textContent = `${h.name} · ${h.os} · up ${duration(h.uptime)}${s.settings.version ? " · ServerDash " + s.settings.version : ""}`;
  $("not-elevated").hidden = h.elevated;

  charts.cpu.set(pct(s.cpu.total), `${h.cores} cores${h.cpu ? " · " + h.cpu : ""}`, s.history);
  const m = s.memory;
  charts.mem.set(m.total ? pct((m.used / m.total) * 100) : "–",
    `${bytes(m.used)} of ${bytes(m.total)}${m.swap_total ? ` · swap ${bytes(m.swap_used)} of ${bytes(m.swap_total)}` : ""}`, s.history);
  const gpus = s.gpus || [], known = gpus.filter((g) => g.utilization !== null);
  if (!gpus.length) charts.gpu.set("None", "No supported graphics card was found.", []);
  else charts.gpu.set(known.length ? pct(Math.max(...known.map((g) => g.utilization))) : "–", gpus.length > 1 ? `Busiest of ${gpus.length} cards` : gpus[0].name, s.history);

  $("cores").replaceChildren(...(s.cpu.cores || []).map((v, i) => meter(`Core ${i + 1}`, v)));
  $("gpus-section").hidden = !gpus.length;
  replaceRows($("gpus"), gpus.map(gpuCard));
  renderApps();
  const ports = s.ports || [];
  $("ports-empty").hidden = ports.length > 0;
  $("port-list").replaceChildren(...ports.map((p) => el("tr", { class: p.open ? "" : "muted" },
    el("td", { class: "num" }, String(p.id)), el("td", { class: "num" }, String(p.port)),
    el("td", {}, p.name, p.open ? null : el("div", { class: "small" }, "not running")))));

  renderHome();

  const events = s.events || [];
  $("events-section").hidden = !events.length;
  $("events").replaceChildren(...events.map((e) => el("li", {}, el("time", {}, new Date(e.time).toLocaleString()), e.text)));
}

function gpuCard(g) {
  const facts = [];
  if (g.temperature !== null) facts.push(`${Math.round(g.temperature)} °C`);
  if (g.power_draw !== null) facts.push(`${Math.round(g.power_draw)} W${g.power_limit !== null ? ` of ${Math.round(g.power_limit)} W` : ""}`);
  const box = el("div", { class: "gpu", data: { id: g.id } }, el("div", {}, el("strong", {}, g.name), el("p", { class: "muted small" }, facts.join(" · "))));
  if (g.utilization !== null) box.append(meter("Usage", g.utilization));
  if (g.memory_used !== null) {
    if (g.memory_total) box.append(meter("Memory", (g.memory_used / g.memory_total) * 100, `${bytes(g.memory_used)} of ${bytes(g.memory_total)}`));
    else box.append(el("div", { class: "meter-row" }, el("span", {}, "Memory"), el("span", {}, bytes(g.memory_used))));
  }
  if (g.power_min !== null && g.power_max !== null && state.host.elevated && state.settings.allow_limits) {
    box.append(el("div", {}, el("button", { onclick: () => openPower(g) }, "Limit power")));
  }
  return box;
}

/* ---- apps ---- */

const CATEGORY = { database: "Database", web: "Web server", app: "App", container: "Container", system: "System" };
const KIND = { systemd: "service", "systemd-user": "user service", container: "container", "windows-service": "service", process: "process" };
// The IDs of an app's ports, in the order the ports are shown.
const sorted = (ports) => ports.slice().sort((a, b) => a - b);
const ids = (a) => sorted(a.ports).map((p) => (a.port_ids || {})[p]).filter(Boolean);
const COLUMNS = [
  ["id", "ID", (a) => Math.min(...ids(a), 1e9)],
  ["name", "Name", (a) => a.name.toLowerCase()],
  ["type", "Type", (a) => (a.label || CATEGORY[a.category]).toLowerCase()],
  ["ports", "Ports", (a) => (a.ports.length ? Math.min(...a.ports) : 1e9)],
  ["cpu", "CPU", (a) => a.cpu_percent],
  ["mem", "RAM", (a) => a.memory_bytes],
  ["gpu", "GPU", (a) => (a.gpu_percent || 0) * 1e15 + (a.gpu_memory_bytes || 0)],
];

function renderHeader() {
  $("apps-header").replaceChildren(...COLUMNS.filter((c) => c[0] !== "gpu" || hasGPU()).map(([key, label]) => {
    const on = key === sortKey;
    return el("th", { "aria-sort": on ? (sortUp ? "ascending" : "descending") : "none" },
      el("button", { onclick: () => { sortUp = on ? !sortUp : ["name", "type", "id", "ports"].includes(key); sortKey = key; renderHeader(); renderApps(true); } },
        label + (on ? (sortUp ? " ↑" : " ↓") : "")));
  }), el("th", {}, el("span", { "aria-label": "Actions" })));
}
const hasGPU = () => !!(state && state.gpus && state.gpus.length);

function use(value, text, limit, limitText) {
  if (!limit) return el("div", { class: "use num" }, text);
  const of = Math.min((value / limit) * 100, 100), bar = el("i");
  bar.style.width = of + "%";
  const level = of >= 95 ? " crit" : of >= 80 ? " warn" : "";
  return el("div", { class: "use num" }, `${level ? "⚠ " : ""}${text} `, el("span", { class: "muted small" }, `limit ${limitText}`),
    el("div", { class: "meter" + level }, bar));
}

let headerFor = null;
function renderApps(force) {
  if (headerFor !== hasGPU()) { headerFor = hasGPU(); renderHeader(); }
  const q = $("search").value.trim().toLowerCase();
  const value = COLUMNS.find((c) => c[0] === sortKey)[2];
  const list = state.apps.filter((a) => (showAll || a.mine) &&
    (!q || (a.label || "").toLowerCase().includes(q) || a.name.toLowerCase().includes(q) || a.detail.toLowerCase().includes(q) || a.ports.some((p) => String(p).includes(q))));
  list.sort((a, b) => {
    const x = value(a), y = value(b), d = x < y ? -1 : x > y ? 1 : 0;
    return (sortUp ? d : -d) || (a.name < b.name ? -1 : 1);
  });
  replaceRows($("apps"), list.map(appRow), force);
  $("apps-empty").hidden = list.length > 0;
  $("apps-empty").textContent = q ? "Nothing matches your search." :
    "No websites, databases or other apps were recognised. Choose “Everything” to see all programs and add yours to this list.";
}

function appRow(a) {
  const l = a.limit || {};
  const many = a.pids.length > 1 ? ` · ${a.pids.length} processes` : "";
  const row = el("tr", { data: { id: a.id } },
    el("td", { class: "num wide port-id", data: { label: "ID" }, title: a.ports.length > 1 ? sorted(a.ports).map((p) => `ID ${(a.port_ids || {})[p] || "–"}: port ${p}`).join("\n") : "" }, few(ids(a))),
    el("td", { class: "wide" }, el("div", { class: "app-name" }, a.name),
      el("div", { class: "app-detail muted small", title: a.detail }, a.detail + many),
      a.limit_error ? el("div", { class: "error small" }, `⚠ Limit not active: ${a.limit_error}`) : null),
    el("td", { data: { label: "Type" } },
      // The name chosen with "serverdash id set" takes the place of the category.
      el("div", { class: "label" }, a.label || CATEGORY[a.category]), el("div", { class: "muted small" }, KIND[a.kind])),
    el("td", { class: "num", data: { label: "Ports" } }, few(sorted(a.ports))),
    el("td", { data: { label: "CPU" } }, a.running ? use(a.cpu_percent, pct(a.cpu_percent), l.cpu_percent, pct(l.cpu_percent)) : "Not running"),
    el("td", { data: { label: "RAM" } }, a.running ? use(a.memory_bytes, bytes(a.memory_bytes), l.memory_bytes, bytes(l.memory_bytes)) : "–"));
  if (hasGPU()) {
    const parts = [];
    if (a.gpu_percent !== null) parts.push(use(a.gpu_percent, pct(a.gpu_percent), l.gpu_percent, pct(l.gpu_percent)));
    if (a.gpu_memory_bytes !== null) parts.push(use(a.gpu_memory_bytes, bytes(a.gpu_memory_bytes), l.gpu_memory_bytes, bytes(l.gpu_memory_bytes)));
    row.append(el("td", { data: { label: "GPU" } }, ...(parts.length ? parts : ["–"])));
  }
  row.append(el("td", { class: "wide" }, el("div", { class: "row-actions" },
    el("button", { onclick: () => setMine(a, !a.mine), title: a.mine ? "Remove from My apps" : "Add to My apps" }, a.mine ? "Hide" : "Add to My apps"),
    !state.settings.allow_limits ? null : el("button", { onclick: () => openLimit(a), disabled: !a.limitable && !a.limit, title: a.limit_note || "" , "aria-label": `Limits of ${a.name}` }, a.limit ? "Edit limits" : "Set limits"))));
  return row;
}
function few(p) {
  if (!p.length) return "–";
  return p.slice(0, 4).join(", ") + (p.length > 4 ? ` +${p.length - 4}` : "");
}
async function setMine(a, mine) {
  try { await api("PUT", "apps/mine", { id: a.id, mine }); } catch (e) { alert(e.message); }
  refresh();
}

/* ---- dialogs ---- */

function openLimit(a) {
  editing = a;
  const l = a.limit || {}, total = state.memory.total, kind = a.kind, windows = /windows/i.test(state.host.os);
  $("limit-title").textContent = `Limits for ${a.name}`;
  $("limit-usage").textContent = a.running ? `Now using ${pct(a.cpu_percent)} CPU and ${bytes(a.memory_bytes)} RAM.` : "Not running at the moment.";
  $("limit-cpu").value = l.cpu_percent || "";
  $("limit-mem").value = l.memory_bytes ? +(l.memory_bytes / MB).toFixed(2) : "";
  $("limit-mem").max = Math.floor(total / MB);
  $("limit-gpu").value = l.gpu_percent || "";
  $("limit-vram").value = l.gpu_memory_bytes ? +(l.gpu_memory_bytes / MB).toFixed(2) : "";
  $("limit-action").value = l.gpu_action || "warn";
  let hint = windows ? "Above the limit, the app is refused more memory; many apps then fail or close." :
    "Above the limit, the system ends the app’s processes.";
  if (!windows && kind === "process") hint += " Memory it already holds is not counted until you restart the app.";
  $("limit-mem-hint").textContent = `This server has ${Math.floor(total / MB)} MB. ${hint}`;
  const gpu = hasGPU();
  for (const id of ["limit-gpu", "limit-vram", "limit-action"]) $(id).disabled = !gpu;
  $("limit-gpu-hint").textContent = gpu ? "Operating systems cannot slow down one app on the GPU, so ServerDash watches it and acts when it uses too much." : "No supported graphics card was found.";
  $("limit-action-label").textContent = `When it stays above the limit for ${state.settings.gpu_limit_seconds} seconds`;
  $("limit-remove").hidden = !a.limit;
  $("limit-save").disabled = !a.limitable;
  $("limit-save").textContent = "Save";
  $("limit-error").textContent = a.limitable ? "" : a.limit_note;
  cpuHint();
  $("limit-dialog").showModal();
}
function cpuHint() {
  const v = parseFloat($("limit-cpu").value), n = state.host.cores;
  $("limit-cpu-hint").textContent = v > 0 && v <= 100 ? `As much as ${+((v / 100) * n).toFixed(2)} of ${n} cores.` : `100% is all ${n} cores.`;
}
async function saveLimit(limit, force) {
  const buttons = $("limit-form").querySelectorAll("button");
  buttons.forEach((b) => { b.disabled = true; });
  try {
    await api("PUT", "apps/limit", { id: editing.id, limit, force });
    $("limit-dialog").close();
    refresh();
  } catch (e) {
    $("limit-error").textContent = e.message + (e.confirm ? ". Press the button again to do it anyway." : "");
    if (e.confirm) { $("limit-save").textContent = "Limit anyway"; confirmed = JSON.stringify(limit); }
  } finally {
    buttons.forEach((b) => { b.disabled = false; });
    $("limit-save").disabled = !editing.limitable;
  }
}
let confirmed = "";
$("limit-form").addEventListener("submit", (e) => {
  e.preventDefault();
  const n = (id) => parseFloat($(id).value) || 0;
  const gpu = n("limit-gpu"), vram = Math.round(n("limit-vram") * MB);
  const limit = { cpu_percent: n("limit-cpu"), memory_bytes: Math.round(n("limit-mem") * MB), gpu_percent: gpu, gpu_memory_bytes: vram };
  if (gpu || vram) limit.gpu_action = $("limit-action").value;
  saveLimit(limit, confirmed === JSON.stringify(limit));
});
$("limit-form").addEventListener("input", () => { confirmed = ""; $("limit-save").textContent = "Save"; $("limit-error").textContent = ""; cpuHint(); });
$("limit-dialog").addEventListener("close", () => { confirmed = ""; });
$("limit-remove").addEventListener("click", () => saveLimit({ cpu_percent: 0, memory_bytes: 0, gpu_percent: 0, gpu_memory_bytes: 0 }, false));

function openPower(g) {
  editingGPU = g;
  $("power-title").textContent = `Power of ${g.name}`;
  $("power-watts").min = Math.ceil(g.power_min);
  $("power-watts").max = Math.floor(g.power_max);
  $("power-watts").value = g.power_limit !== null ? Math.round(g.power_limit) : "";
  $("power-hint").textContent = `Between ${Math.ceil(g.power_min)} and ${Math.floor(g.power_max)} watts. Less power makes the whole card slower and cooler, for every app.`;
  $("power-error").textContent = "";
  $("power-dialog").showModal();
}
$("power-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  try {
    await api("PUT", "gpu/power", { id: editingGPU.id, watts: parseFloat($("power-watts").value) });
    $("power-dialog").close();
    refresh();
  } catch (err) { $("power-error").textContent = err.message; }
});

$("change-password").addEventListener("click", () => { $("password-form").reset(); $("pw-error").textContent = ""; $("password-dialog").showModal(); });
$("password-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  try {
    await api("PUT", "password", { current: $("pw-current").value, new: $("pw-new").value });
    $("password-dialog").close();
  } catch (err) { $("pw-error").textContent = err.message; }
});
document.querySelectorAll("[data-close]").forEach((b) => b.addEventListener("click", () => b.closest("dialog").close()));

/* ---- terminal ---- */

let socket = null, term = null, fit = null, trust = "";

function closeTerminal() {
  if (socket) { const s = socket; socket = null; s.close(); }
  if (term) { term.dispose(); term = null; }
  $("ssh-password").value = "";
}
function askSSH(message) {
  socket = null;
  if (term) { term.dispose(); term = null; }
  $("terminal").hidden = true;
  $("ssh-form").hidden = false;
  $("ssh-connect").disabled = false;
  $("ssh-connect").textContent = trust ? "Trust the new key and connect" : "Connect";
  $("ssh-error").textContent = message;
  $("terminal-status").textContent = "";
}
function startTerminal() {
  trust = "";
  if (!$("ssh-user").value) $("ssh-port").value = state ? state.settings.ssh_port : 22;
  askSSH("");
  $($("ssh-user").value ? "ssh-password" : "ssh-user").focus();
}
$("ssh-form").addEventListener("input", () => { trust = ""; $("ssh-connect").textContent = "Connect"; });
$("ssh-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  $("ssh-connect").disabled = true;
  $("ssh-error").textContent = "";
  $("terminal-status").textContent = "Connecting…";
  let ws;
  try { ws = await openSocket("terminal"); } catch (err) { $("terminal-status").textContent = ""; $("ssh-error").textContent = err.message; $("ssh-connect").disabled = false; return; }
  if (!windows.has("terminal")) { ws.close(); return; }
  socket = ws;
  const enc = new TextEncoder();
  let ready = false, over = false;
  const send = (d) => { if (ws.readyState === WebSocket.OPEN) ws.send(d); };
  const ended = (text) => {
    if (over) return;
    over = true;
    $("terminal-status").textContent = text;
    term.options.disableStdin = true;
  };
  ws.onopen = () => {
    send(JSON.stringify({ username: $("ssh-user").value.trim(), password: $("ssh-password").value, port: Number($("ssh-port").value), trust, cols: 80, rows: 24 }));
  };
  ws.onmessage = (m) => {
    if (socket !== ws) return;
    if (typeof m.data !== "string") { term.write(new Uint8Array(m.data)); return; }
    const n = JSON.parse(m.data);
    if (n.type === "error") {
      trust = n.fingerprint || "";
      askSSH(n.message + (trust ? ` New key: ${trust}` : ""));
    } else if (n.type === "exit") {
      ended("The session has ended.");
    } else if (n.type === "ready") {
      ready = true;
      trust = "";
      $("ssh-password").value = "";
      $("ssh-form").hidden = true;
      $("terminal").hidden = false;
      $("terminal-status").textContent = `Signed in as ${$("ssh-user").value.trim()}`;
      term = new Terminal({ fontSize: 14, fontFamily: "ui-monospace, Menlo, Consolas, monospace", cursorBlink: true, theme: { background: "#191919", foreground: "#efefef" } });
      fit = new FitAddon.FitAddon();
      term.loadAddon(fit);
      term.open($("terminal"));
      term.onData((d) => send(enc.encode(d)));
      term.onBinary((d) => send(Uint8Array.from(d, (c) => c.charCodeAt(0))));
      term.onResize(({ cols, rows }) => send(JSON.stringify({ cols, rows })));
      fit.fit();
      term.focus();
    }
  };
  ws.onclose = () => {
    if (socket !== ws) return;
    if (ready) ended("The connection was closed.");
    else askSSH("Could not open the terminal. Try again.");
  };
});
new ResizeObserver(() => { if (term && !$("terminal").hidden) fit.fit(); }).observe($("terminal"));

/* ---- page ---- */

$("login-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  $("login-error").textContent = "";
  try {
    await api("POST", "login", { username: $("username").value.trim(), password: $("password").value });
    $("password").value = "";
    refresh();
  } catch (err) { $("login-error").textContent = err.status ? err.message : "The server does not answer."; }
});
$("logout").addEventListener("click", async () => { await api("POST", "logout").catch(() => {}); round++; signedOut(); });
$("search").addEventListener("input", () => renderApps(true));
for (const [id, all] of [["show-mine", false], ["show-all", true]]) {
  $(id).addEventListener("click", () => {
    showAll = all;
    $("show-mine").setAttribute("aria-pressed", String(!all));
    $("show-all").setAttribute("aria-pressed", String(all));
    renderApps(true);
  });
}
document.addEventListener("visibilitychange", () => { if (!document.hidden && $("login").hidden) refresh(); });
