// Runs in every page, apart from the page's own scripts. The list of a <select>
// is a window of its own, which is missing in the picture that is sent, so this
// draws one in the page.
(() => {
  let close = null;
  const usable = (s) => s instanceof HTMLSelectElement && !s.disabled && !s.multiple && s.size <= 1;
  const style = (e, o) => { Object.assign(e.style, o); return e; };
  const open = (s) => {
    const at = s.getBoundingClientRect(), below = innerHeight - at.bottom, up = below < 200 && at.top > below;
    const box = style(document.createElement("div"), { all: "initial", position: "fixed", zIndex: 2147483647, left: Math.max(0, Math.min(at.left, innerWidth - at.width)) + "px", minWidth: at.width + "px",
      maxHeight: Math.max(80, Math.min((up ? at.top : below) - 8, 420)) + "px", overflow: "auto", background: "#1f1f1f", color: "#efefef", border: "1px solid #5f5f5f", borderRadius: "6px", padding: "4px 0", boxSizing: "border-box", font: "14px system-ui, sans-serif", boxShadow: "0 8px 30px rgba(0,0,0,.5)",
      ...(up ? { top: "auto", bottom: innerHeight - at.top + "px" } : { top: at.bottom + "px", bottom: "auto" }) });
    const rows = [];
    let on = s.selectedIndex;
    const mark = (i) => { on = i; for (const r of rows) r.row.style.background = r.index === i ? "#2370cd" : "transparent"; };
    const choose = (i) => {
      close();
      if (i === s.selectedIndex) return;
      s.selectedIndex = i;
      for (const type of ["input", "change"]) s.dispatchEvent(new Event(type, { bubbles: true, composed: true }));
    };
    let group = null;
    [...s.options].forEach((o, index) => {
      const parent = o.parentElement instanceof HTMLOptGroupElement ? o.parentElement : null;
      if (parent && parent !== group) box.append(Object.assign(style(document.createElement("div"), { padding: "5px 12px", fontWeight: "600", color: "#a6a6a6" }), { textContent: parent.label }));
      group = parent;
      if (o.hidden) return;
      const off = o.disabled || parent && parent.disabled;
      const row = Object.assign(style(document.createElement("div"), { padding: "5px 12px", whiteSpace: "nowrap", cursor: "default", minHeight: "1.2em", color: off ? "#8a8a8a" : "" }), { textContent: o.label });
      box.append(row);
      if (off) return;
      rows.push({ row, index });
      row.addEventListener("mousemove", () => mark(index));
      row.addEventListener("mouseup", (e) => { e.stopPropagation(); choose(index); });
    });
    const outside = (e) => { if (!e.composedPath().includes(box)) { const same = e.composedPath().includes(s); close(); if (same) { e.preventDefault(); e.stopImmediatePropagation(); } } else e.preventDefault(); };
    const key = (e) => {
      const i = rows.findIndex((r) => r.index === on), move = { ArrowDown: i + 1, ArrowUp: i - 1, Home: 0, End: rows.length - 1 }[e.key];
      if (move !== undefined) { const r = rows[Math.max(0, Math.min(move, rows.length - 1))]; if (r) { mark(r.index); r.row.scrollIntoView({ block: "nearest" }); } } else if (e.key === "Enter" || e.key === " ") choose(on); else if (e.key === "Escape" || e.key === "Tab") close();
      if (e.key !== "Tab") { e.preventDefault(); e.stopImmediatePropagation(); }
    };
    const scroll = (e) => { if (e.target !== box) close(); };
    close = () => { close = null; box.remove(); removeEventListener("mousedown", outside, true); removeEventListener("keydown", key, true); removeEventListener("scroll", scroll, true); };
    addEventListener("mousedown", outside, true);
    addEventListener("keydown", key, true);
    (s.closest("dialog[open]") || document.documentElement).append(box);
    // Above everything else, also above dialogs.
    try { box.popover = "manual"; box.style.margin = "0"; box.style.right = "auto"; box.showPopover(); } catch { /* it is still shown */ }
    mark(on);
    const chosen = rows.find((r) => r.index === on);
    if (chosen) chosen.row.scrollIntoView({ block: "nearest" });
    setTimeout(() => { if (close) addEventListener("scroll", scroll, true); }, 50);
  };
  addEventListener("mousedown", (e) => {
    const s = e.composedPath().find((x) => x instanceof HTMLSelectElement);
    if (close || e.button || !usable(s)) return;
    e.preventDefault();
    s.focus();
    open(s);
  }, true);
  addEventListener("keydown", (e) => {
    const s = e.composedPath()[0];
    if (close || !usable(s) || !(e.key === " " || e.key === "Enter" || e.altKey && e.key === "ArrowDown")) return;
    e.preventDefault();
    open(s);
  }, true);
})();
