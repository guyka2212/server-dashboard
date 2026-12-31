"use strict";
const all = (s) => [...document.querySelectorAll(s)];

// "Show me" and the buttons above the demo open something inside it.
const dash = document.getElementById("dash");
for (const b of all("[data-show]")) b.addEventListener("click", () => {
  const r = dash.getBoundingClientRect();
  if (r.top < 0 || r.bottom > innerHeight + 80) dash.scrollIntoView({ block: "center" });
  dash.contentWindow.postMessage({ show: b.dataset.show }, location.origin);
});

// The list of apps comes from the program itself.
const DRAWN = ["minecraft", "minecraft-bedrock", "cloudflared", "mysql"]; // no logo, see logos/NOTICE.txt
fetch("catalog.json").then((r) => (r.ok ? r.json() : Promise.reject())).then((list) => {
  const make = (tag, props, ...children) => { const e = Object.assign(document.createElement(tag), props); e.append(...children); return e; };
  document.getElementById("apps").replaceChildren(...list.map((a) => {
    const mark = make("span", { className: "mark letter" }, a.name[0]);
    if (!DRAWN.includes(a.id)) {
      const img = make("img", { alt: "", loading: "lazy", src: `demo/logos/${a.id}.${a.id === "playit" ? "png" : "svg"}` });
      img.onerror = () => { mark.className = "mark letter"; mark.replaceChildren(a.name[0]); };
      mark.className = "mark";
      mark.replaceChildren(img);
    }
    mark.setAttribute("aria-hidden", "true");
    return make("li", {}, mark, make("span", {}, a.name, make("small", {}, a.category)));
  }));
}, () => {});

function choose(os) {
  for (const b of all("[data-os]")) b.setAttribute("aria-pressed", String(b.dataset.os === os));
  for (const e of all("[data-for]")) e.hidden = e.dataset.for !== os;
}
for (const b of all("[data-os]")) b.addEventListener("click", () => choose(b.dataset.os));

for (const b of all(".copy")) b.addEventListener("click", async () => {
  const code = b.parentElement.querySelector("code");
  try { await navigator.clipboard.writeText(code.textContent); b.textContent = "Copied"; } catch { getSelection().selectAllChildren(code); b.textContent = "Press Ctrl+C"; }
  setTimeout(() => { b.textContent = "Copy"; }, 2000);
});

// YouTube is only loaded once somebody wants to see the video.
document.getElementById("play").addEventListener("click", (e) => {
  if (e.ctrlKey || e.metaKey || e.shiftKey) return; // a new tab
  e.preventDefault();
  const id = new URL(e.currentTarget.href).pathname.slice(1);
  const frame = Object.assign(document.createElement("iframe"), { src: `https://www.youtube-nocookie.com/embed/${id}?autoplay=1&rel=0`, title: "ServerDash video", allow: "autoplay; encrypted-media; fullscreen; picture-in-picture", referrerPolicy: "strict-origin-when-cross-origin" });
  e.currentTarget.replaceWith(frame);
  frame.focus();
});
