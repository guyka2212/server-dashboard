"use strict";
// Runs after the scripts of ServerDash and shares their variables.
$("change-password").hidden = $("logout").hidden = true; // there is no account in the demo

// The page of an installed app is a note, because nothing is really installed.
addressOf = () => new URL("../demo-app.html", location.href).href;

// Nobody should type a real password into a demo.
const reallyStart = startTerminal;
startTerminal = () => {
  reallyStart();
  $("ssh-user").value = "demo";
  $("ssh-password").value = "demo-password";
  for (const id of ["ssh-user", "ssh-password", "ssh-port"]) $(id).readOnly = true;
  $("ssh-connect").focus({ preventScroll: true });
};

// The buttons of the website around the demo.
const demoUntil = async (f) => { for (let i = 0; i < 50 && !f(); i++) await new Promise((ok) => setTimeout(ok, 100)); return f(); };
async function demoShow(what) {
  if (!await demoUntil(() => state && shop)) return;
  document.querySelectorAll("dialog[open]").forEach((d) => d.close());
  if (what === "limit") {
    openBuiltin("running");
    const a = state.apps.find((x) => x.id === "app-minecraft");
    if (a) openLimit(a);
  } else if (what === "terminal") {
    const fresh = !windows.has("terminal");
    openBuiltin("terminal");
    if (fresh) $("ssh-form").requestSubmit();
  } else openBuiltin(what);
}
addEventListener("message", (e) => { if (e.origin === location.origin && e.data && typeof e.data.show === "string" && (e.data.show === "limit" || Object.hasOwn(BUILTIN, e.data.show))) demoShow(e.data.show); });
