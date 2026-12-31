"use strict";
// A made-up server for the demo on the website. It answers in the browser what a
// real ServerDash would answer. Nothing is sent anywhere, and a reload resets it.
const demo = (() => {
  const GB = 1024 ** 3, CORES = 8, START = Date.now();
  // [CPU % of the whole server it wants, RAM in GB, GPU %]
  const NEEDS = { minecraft: [84, 2.3], jellyfin: [4.4, .74, 11], immich: [6, 1.6], ollama: [9, 3.1, 24], homeassistant: [2, .5], plex: [3.5, .6] };
  const service = (id, name, kind, category, detail, port, cpu, ram, mine = true) => ({ id, name, kind, category, detail, port, needs: [cpu, ram], mine });
  const programs = [
    service("website", "my-website", "systemd", "web", "node /srv/my-website/index.js", 3000, 3.2, .21),
    service("postgresql", "PostgreSQL", "systemd", "database", "/usr/lib/postgresql/17/bin/postgres", 5432, 1.8, .38),
    service("sshd", "sshd", "systemd", "system", "/usr/sbin/sshd -D", 22, 0, .01, false),
    service("cron", "cron", "systemd", "system", "/usr/sbin/cron -f", 0, 0, .004, false),
    service("journald", "systemd-journald", "systemd", "system", "/usr/lib/systemd/systemd-journald", 0, .1, .06, false),
  ];
  const limits = {}, mine = {}, use = {}, ids = { 3000: 1, 5432: 2, 8096: 3, 25565: 4, 8787: 5, 22: 6 };
  const history = [], installed = {}, notes = [];
  let apps = [], watts = 170, seen = 0;
  const shortcuts = [
    { id: "project1", name: "Project 1", user: "demo", port: 3000, running: true, commands: "cd /home/demo/project1\nnpm start", output: "> project1@1.0.0 start\n> node index.js\n\nListening on port 3000" },
    { id: "backup", name: "Back up photos", user: "demo", port: 0, running: false, commands: "cd /home/demo\n./backup.sh photos", output: "" },
  ];

  const wave = (k, t) => Math.sin(t / 1900 + k * 1.7) * .6 + Math.sin(t / 730 + k) * .4;
  const portOf = (a) => Object.values(installed[a.id].chosen)[0] || 0;
  function idOf(port) { return ids[port] ||= Math.max(...Object.values(ids)) + 1; }

  function running() {
    const list = programs.map((p) => ({ ...p, ports: p.port ? [p.port] : [] }));
    for (const a of apps) {
      const i = installed[a.id];
      if (i && i.state === "running") list.push({ id: "app-" + a.id, name: a.name, kind: "container", category: "container", detail: a.id === "minecraft" ? "itzg/minecraft-server" : a.id, ports: portOf(a) ? [portOf(a)] : [], needs: NEEDS[a.id] || [1.5, .3], mine: true });
    }
    for (const s of shortcuts) if (s.running && s.id !== "project1") list.push({ id: "own-" + s.id, name: s.name, kind: "process", category: "app", detail: s.commands.split("\n").pop(), ports: s.port ? [s.port] : [], needs: [.8, .1], mine: true });
    return list;
  }

  // One measurement. An app moves towards what it wants, or to its limit.
  function measure() {
    const t = Date.now(), list = running();
    let total = 2.5, ram = 6.4 * GB, gpu = 2;
    list.forEach((a, k) => {
      const l = limits[a.id] || {}, want = a.needs[0] * (1 + .08 * wave(k, t));
      const goal = Math.min(want, l.cpu_percent || 100), u = use[a.id] ||= { cpu: goal, ram: a.needs[1] * GB };
      u.cpu += (goal - u.cpu) * .7;
      u.ram = Math.min(a.needs[1] * GB * (1 + .02 * wave(k + 3, t)), l.memory_bytes || Infinity);
      u.gpu = a.needs[2] ? Math.min(a.needs[2] * (1 + .1 * wave(k + 5, t)), l.gpu_percent || 100) : null;
      total += u.cpu; ram += u.ram; gpu += u.gpu || 0;
    });
    total = Math.min(total, 99);
    const cores = Array.from({ length: CORES }, (_, i) => Math.min(100, Math.max(1, total + wave(i * 2.3, t * 1.4) * Math.min(14, (101 - total) * .6 + 2))));
    return { t, list, total: cores.reduce((a, b) => a + b) / CORES, cores, ram, gpu: Math.min(gpu, 100) };
  }
  function record(m) { history.push({ t: m.t, cpu: m.total, mem: m.ram / (32 * GB) * 100, gpu: m.gpu }); while (history.length > 400) history.shift(); }

  function state() {
    const m = measure();
    if (m.t - seen > 700) { record(m); seen = m.t; }
    const ports = m.list.flatMap((a) => a.ports.map((p) => ({ id: idOf(p), port: p, name: a.name, open: true })));
    ports.push({ id: 5, port: 8787, name: "ServerDash", open: true });
    return {
      time: m.t,
      host: { name: "demo-server", os: "ubuntu 24.04", cpu: "", cores: CORES, uptime: 86400 * 41 + 22320 + (m.t - START) / 1000, elevated: true },
      cpu: { total: m.total, cores: m.cores }, memory: { total: 32 * GB, used: m.ram, swap_total: 0, swap_used: 0 },
      gpus: [{ id: "g0", name: "GeForce RTX 3060", utilization: m.gpu, temperature: 41 + m.gpu * .3, power_draw: Math.min(18 + m.gpu * 1.5, watts), power_limit: watts, power_min: 100, power_max: 212, memory_used: 1.4 * GB, memory_total: 12 * GB }],
      apps: m.list.map((a) => ({
        id: a.id, name: a.name, kind: a.kind, category: a.category, detail: a.detail, pids: [1], ports: a.ports, port_ids: Object.fromEntries(a.ports.map((p) => [p, idOf(p)])), running: true,
        mine: mine[a.id] ?? a.mine, cpu_percent: use[a.id].cpu, memory_bytes: use[a.id].ram, gpu_percent: use[a.id].gpu, gpu_memory_bytes: use[a.id].gpu === null ? null : .6 * GB,
        limitable: a.category !== "system", limit_note: a.category === "system" ? "Part of the operating system" : "", limit: limits[a.id] || null,
      })),
      history: history.slice(), events: notes, ports: ports.sort((a, b) => a.id - b.id),
      settings: { title: "ServerDash", refresh_seconds: 1, history_minutes: 5, allow_limits: true, terminal: true, installs: true, shortcuts: true, shortcuts_user: "demo", own_apps: true, browser: true, browser_ready: true, secure: true, self_signed: false, ssh_port: 22, gpu_limit_seconds: 10 },
    };
  }

  const wait = (ms) => new Promise((ok) => setTimeout(ok, ms));
  function put(a, values, ports, isPublic) {
    const chosen = Object.fromEntries(a.ports.map((p) => [p.key, ports[p.key] || p.default]));
    installed[a.id] = { state: "running", since: Date.now(), values, chosen, is_public: isPublic, answer: "" };
  }
  async function busy(a, action, steps, then) {
    for (const step of steps) { a.busy = { action, step }; await wait(1300); }
    a.busy = null;
    then();
  }
  function overview() {
    return { docker: { ok: true, reason: "", can_install: false, nvidia: false }, apps: apps.map((a) => {
      const i = installed[a.id], up = i && Math.round((Date.now() - i.since) / 60000);
      return { ...a, busy: undefined, ...(i ? { installed: true, state: i.state, detail: i.state === "running" ? (up > 1 ? `Up ${up} minutes` : "Up less than a minute") : "", folder: "/srv/serverdash/" + a.id, media: a.media && "/srv/serverdash/media", values: i.values, chosen: i.chosen, is_public: i.is_public } : {}), ...(a.busy || {}) };
    }) };
  }
  const LOGS = { minecraft: ["Starting Minecraft server on *:25565", "Preparing level \"world\"", "Preparing spawn area: 100%", "Done! For help, type \"help\""].map((l) => "[Server thread/INFO]: " + l).join("\n") };
  function command(id, line) {
    const say = line.match(/^\/?say (.+)/);
    installed[id].answer += `> ${line}\n` + (say ? `[Server] ${say[1]}\n` : /^\/?list$/.test(line) ? "There are 3 of a max of 20 players online: Alex, Steve, Creeper\n" : /^\/?help$/.test(line) ? "Try: list, say hello\n" : "In this demo the game only knows: list, say, help\n");
  }

  const bad = (error, status = 400, more = {}) => ({ status, body: { error, ...more } });
  const ok = (body = { ok: true }) => ({ status: 200, body });
  function answer(method, path, body) {
    const [what, id, act] = path.split("/");
    if (what === "state") return ok(state());
    if (what === "socket") return ok({ ticket: "demo" });
    if (what === "browser") return ok({ ready: true, docker: { ok: true } });
    if (what === "tools") return ok({ dir: "", tools: [], problems: [] });
    if (path === "apps/limit") {
      const l = body.limit;
      if (l.memory_bytes && l.memory_bytes < use[body.id].ram && !body.force) return bad("This app already uses more memory than that. The system may kill it right away", 409, { confirm: true });
      if (l.cpu_percent || l.memory_bytes || l.gpu_percent || l.gpu_memory_bytes) limits[body.id] = l; else delete limits[body.id];
      return ok();
    }
    if (path === "apps/mine") { mine[body.id] = body.mine; return ok(); }
    if (path === "gpu/power") { watts = body.watts; return ok(); }
    if (what === "installs") {
      if (!id) return ok(overview());
      const a = apps.find((x) => x.id === id), i = installed[id];
      if (!act && method === "PUT") {
        const agree = a.fields.find((f) => f.agree && body.values[f.key] !== "true");
        if (agree) return bad(`Please accept first: ${agree.label}`);
        if (i) busy(a, "Restarting", ["Restarting " + a.name], () => put(a, body.values, body.ports, body.public));
        else busy(a, "Installing", ["Downloading " + a.name, "Starting " + a.name], () => put(a, body.values, body.ports, body.public));
        return ok();
      }
      if (act === "ports") return ok({});
      if (act === "logs") return ok({ logs: LOGS[id] || `${a.name} is ready.`, answer: i ? i.answer : "", busy: false });
      if (act === "secrets") return ok(Object.fromEntries(a.fields.filter((f) => f.type === "password").map((f) => [f.key, "only-a-demo"])));
      if (act === "command") { command(id, body.line); return ok(); }
      if (act === "open") return ok({ port: portOf(a), secure: true, path: `#${encodeURIComponent(a.name)}` });
      if (act === "remove") { delete installed[id]; delete limits["app-" + id]; return ok(); }
      if (act === "run") {
        if (body.what === "stop") i.state = "stopped";
        else busy(a, { start: "Starting", restart: "Restarting", update: "Updating" }[body.what], [a.name], () => { i.state = "running"; i.since = Date.now(); });
        return ok();
      }
    }
    if (what === "shortcuts") {
      if (method === "GET" && !id) return ok(shortcuts.map((s) => ({ ...s })));
      if (method === "POST" && !id) {
        const old = shortcuts.find((s) => s.id === body.id), s = old || { id: "s" + Date.now(), user: "demo", running: false, output: "" };
        Object.assign(s, { name: body.name, commands: body.commands, port: body.port });
        if (!old) shortcuts.push(s);
        return ok();
      }
      const s = shortcuts.find((x) => x.id === id);
      if (method === "DELETE") { shortcuts.splice(shortcuts.indexOf(s), 1); return ok(); }
      if (act === "output") return ok({ output: s.output });
      if (act === "open") return ok({ port: s.port, secure: true, path: `#${encodeURIComponent(s.name)}` });
      if (act === "stop") { s.running = false; s.code = 143; return ok(); }
      if (act === "start") {
        s.running = true; delete s.code;
        s.output = s.commands.split("\n").map((l) => "$ " + l).join("\n") + "\n" + (s.port ? `Listening on port ${s.port}` : "This is a demo, so nothing really runs.");
        if (!s.port) setTimeout(() => { s.running = false; s.code = 0; s.output += "\nDone."; }, 3000);
        return ok();
      }
    }
    return bad("The demo cannot do this.", 404);
  }

  const real = window.fetch.bind(window);
  const ready = real("../catalog.json").then((r) => r.json()).then((list) => {
    apps = list;
    for (const id of ["minecraft", "jellyfin"]) {
      const a = apps.find((x) => x.id === id);
      if (a) { put(a, Object.fromEntries(a.fields.map((f) => [f.key, f.default])), {}, id === "minecraft"); installed[id].since -= 9 * 60000; }
    }
    // Five minutes of the past: Minecraft was started about a minute ago.
    const now = Date.now();
    for (let s = 300; s > 0; s -= 2) {
      const t = now - s * 1000, on = Math.min(Math.max((62 - s) / 6, 0), 1);
      history.push({ t, cpu: 14 + 3 * wave(1, t) + on * 80, mem: 24 + on * 7 + wave(4, t) * .4, gpu: 13 + 3 * wave(2, t) });
    }
  });
  window.fetch = async (url, o = {}) => {
    if (!String(url).startsWith("api/")) return real(url, o);
    await ready;
    const r = answer(o.method || "GET", String(url).slice(4), o.body ? JSON.parse(o.body) : null);
    return new Response(JSON.stringify(r.body), { status: r.status, headers: { "Content-Type": "application/json" } });
  };

  /* A pretend shell for the terminal. */
  const FILES = "backup.sh  photos  project1";
  const SHELL = {
    help: () => "This is a pretend shell. Try: ls, uptime, whoami, date, echo, clear, exit",
    ls: () => FILES, whoami: () => "demo", pwd: () => "/home/demo", date: () => new Date().toString(), echo: (a) => a.join(" "),
    uptime: () => ` ${new Date().toTimeString().slice(0, 8)} up 41 days,  6:12,  1 user,  load average: ${(state().cpu.total / 100 * CORES).toFixed(2)}`,
    serverdash: (a) => (a[0] === "id" ? "ID  PORT   NAME\n" + state().ports.map((p) => `${String(p.id).padEnd(4)}${String(p.port).padEnd(7)}${p.name}`).join("\n") : "Try: serverdash id list"),
    sudo: (a) => (a.length ? run(a.join(" ")) : "usage: sudo COMMAND"), cd: () => "",
  };
  function run(line) {
    const [name, ...a] = line.trim().split(/\s+/);
    return !name ? "" : Object.hasOwn(SHELL, name) ? SHELL[name](a) : `${name}: not in this demo. Type help.`;
  }
  class Shell {
    constructor() { this.readyState = 0; this.line = ""; setTimeout(() => { this.readyState = 1; this.onopen(); }, 50); }
    print(text) { this.onmessage({ data: new TextEncoder().encode(text.replace(/\n/g, "\r\n")).buffer }); }
    prompt() { this.print("\x1b[1;32mdemo@demo-server\x1b[0m:\x1b[1;34m~\x1b[0m$ "); }
    send(d) {
      if (typeof d === "string") {
        if (this.on) return; // a new size
        this.on = true;
        setTimeout(() => { this.onmessage({ data: '{"type":"ready"}' }); this.print("A pretend shell. Type help to see what it knows.\n"); this.prompt(); }, 200);
        return;
      }
      const text = new TextDecoder().decode(d);
      if (text[0] === "\x1b") return; // arrow keys
      for (const c of text) {
        if (c === "\r") {
          const l = this.line.trim();
          this.line = "";
          this.print("\n");
          if (l === "exit") { this.onmessage({ data: '{"type":"exit"}' }); return; }
          if (l === "clear") this.print("\x1b[2J\x1b[H"); else { const r = run(l); if (r) this.print(r + "\n"); }
          this.prompt();
        } else if (c === "\x7f") { if (this.line) { this.line = this.line.slice(0, -1); this.print("\b \b"); } } else if (c === "\x03") { this.line = ""; this.print("^C\n"); this.prompt(); } else if (c >= " ") { this.line += c; this.print(c); }
      }
    }
    close() {}
  }
  // The built-in browser: pictures of pages that say what would be there.
  class Pages {
    constructor() { this.readyState = 1; this.tabs = new Map(); this.last = this.active = this.n = 0; setTimeout(() => this.onopen(), 50); }
    say(m) { setTimeout(() => this.onmessage({ data: JSON.stringify(m) }), 0); }
    tell(t, active) { this.say({ type: "tab", tab: t.id, url: t.url, title: t.title, app: t.app, active }); if (this.active === t.id) this.draw(t); }
    fill(t, a) {
      const known = a.app && apps.find((x) => x.id === a.app), s = a.app && shortcuts.find((x) => "shortcut-" + x.id === a.app);
      t.app = a.app;
      t.url = a.app ? `http://${s ? "localhost" : a.app + ".localhost"}:${s ? s.port : portOf(known)}/` : /^https?:/.test(a.url) ? a.url : "http://" + a.url;
      t.title = known ? known.name : s ? s.name : t.url.replace(/^https?:\/\/|\/$/g, "");
    }
    send(d) {
      const a = JSON.parse(d), t = this.tabs.get(a.tab);
      if (a.do === "size") { const first = !this.size; this.size = a; if (first) this.say({ type: "ready" }); else if (this.active) this.draw(this.tabs.get(this.active)); }
      if (a.do === "new") { const n = { id: ++this.last }; this.fill(n, a); this.tabs.set(n.id, n); this.active = n.id; this.tell(n, true); }
      if (a.do === "go" && t) { this.fill(t, a); this.tell(t); }
      if (a.do === "show" && t) { this.active = t.id; this.draw(t); }
      if (a.do === "close" && t) { this.tabs.delete(t.id); this.say({ type: "closed", tab: t.id }); }
    }
    draw(t) {
      const { w, h, scale } = this.size, c = Object.assign(document.createElement("canvas"), { width: w * scale, height: h * scale }), g = c.getContext("2d");
      g.scale(scale, scale); g.fillStyle = "#14181d"; g.fillRect(0, 0, w, h); g.textAlign = "center";
      g.fillStyle = "#efefef"; g.font = `700 ${Math.min(34, w / 14)}px system-ui, sans-serif`; g.fillText(t.title, w / 2, h / 2 - 20);
      g.fillStyle = "#a6a6a6"; g.font = `${Math.min(16, w / 26)}px system-ui, sans-serif`; g.fillText("On your own server, the real page is here.", w / 2, h / 2 + 14);
      c.toBlob(async (b) => { const head = new DataView(new ArrayBuffer(8)); head.setUint32(0, t.id); head.setUint32(4, ++this.n); this.onmessage({ data: await new Blob([head, b]).arrayBuffer() }); }, "image/jpeg", .9);
    }
    close() {}
  }
  window.WebSocket = function (url) { return String(url).includes("api/browser/") ? new Pages() : new Shell(); };
  window.WebSocket.OPEN = 1;
  return { ready };
})();
