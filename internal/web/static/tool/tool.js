"use strict";
// Helpers for your own apps and tools. See HOWTOMAKEYOUROWNAPPS.md.
const ServerDash = {
  async call(method, path, body) {
    const r = await fetch("/.serverdash/api/" + path, { method, body });
    const data = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(data.error || `ServerDash answered ${r.status}. Close the window and open it again.`);
    return data;
  },
  // Everything the dashboard shows. Needs the permission "status".
  status() { return this.call("GET", "status"); },
  // Runs a command from app.json and returns { code, output }.
  run(name, input = "") { return this.call("POST", "run/" + encodeURIComponent(name), input); },
  // Limits an app from status().apps. Needs the permission "limits".
  limit(id, limit) { return this.call("POST", "limit", JSON.stringify({ id, limit })); },
  // These need the permission "shortcuts".
  shortcuts() { return this.call("GET", "shortcuts"); },
  startShortcut(id) { return this.call("POST", `shortcuts/${encodeURIComponent(id)}/start`); },
  stopShortcut(id) { return this.call("POST", `shortcuts/${encodeURIComponent(id)}/stop`); },
};
