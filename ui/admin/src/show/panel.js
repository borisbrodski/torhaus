// The panel of the block that was clicked: what it is in plain words, how it
// is right now, what the installation says about it, and what a human can do.
// Every value is written as text, never as markup: some of it comes from
// configuration and from services that are not ours.
import { describe, CONSEQUENCE, PLACES } from "./logic.js";

const NS = "http://www.w3.org/2000/svg";
const RING = { human: [0, 0, 96], gate: [0, -16, 152], wall: [-104, -335, 208, 700], judge: [0, 0, 66], trusted: [0, 0, 80], harness: [0, 0, 124], research: [0, 0, 124], lockModel: [0, 0, 90], lockWeb: [0, 0, 90], model: [0, 0, 98], web: [0, 0, 88], watch: [0, 0, 64] };
const WHO = "torhaus.admin.who";

let snap = null;
let simulated = false;
let open = null; // the station whose panel is open
let asking = null; // the action waiting for its second click
let message = null; // { text, cls } after an action
let after = () => {};

const h = (tag, cls, text) => {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text != null) e.textContent = text;
  return e;
};
const box = () => document.getElementById("panel");

function ring(station) {
  document.getElementById("pick")?.remove();
  document.querySelectorAll(".station.selected").forEach((n) => n.classList.remove("selected"));
  if (!station) return;
  const g = document.getElementById("st-" + station);
  if (!g) return;
  g.classList.add("selected");
  // A circle round most blocks; the wall is tall, so it gets a frame.
  const [x, y, r, hgt] = RING[station] ?? [0, 0, 100];
  const c = document.createElementNS(NS, hgt ? "rect" : "circle");
  c.setAttribute("id", "pick");
  const attrs = hgt ? { x, y, width: r, height: hgt, rx: 30 } : { cx: x, cy: y, r };
  for (const [k, v] of Object.entries(attrs)) c.setAttribute(k, v);
  g.appendChild(c);
}

export function close() {
  open = asking = message = null;
  ring(null);
  box().hidden = true;
}

export function show(station) {
  if (open === station) return close();
  open = station;
  asking = message = null;
  ring(station);
  render();
}

async function act(a, user, password) {
  const body = { kind: a.kind, name: a.name, verb: a.verb };
  if (snap?.actions !== "open") Object.assign(body, { user, password });
  try {
    const r = await fetch("api/act", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
    const j = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(j.error ?? "refused");
    try {
      if (user) localStorage.setItem(WHO, user);
    } catch {
      /* the name is a convenience */
    }
    asking = null;
    message = { text: a.verb === "stop" ? "Stopped. The picture follows in a few seconds." : "Started. The picture follows in a few seconds.", cls: "note" };
    after();
  } catch (err) {
    message = { text: String(err.message || err), cls: "err" };
  }
  render();
}

function confirm(a, root) {
  const stop = a.verb === "stop";
  const login = snap?.actions !== "open";
  root.append(h("p", "", `${stop ? "Stop" : "Start"} ${a.label}? ${CONSEQUENCE[`${a.kind}/${a.verb}`]}`));
  let user, password;
  if (login) {
    const l1 = h("label", "", "YOUR MATRIX NAME");
    user = h("input");
    user.autocomplete = "username";
    try {
      user.value = localStorage.getItem(WHO) ?? "";
    } catch {
      /* no storage, no remembered name */
    }
    l1.append(user);
    const l2 = h("label", "", "YOUR PASSWORD");
    password = h("input");
    password.type = "password";
    password.autocomplete = "current-password";
    l2.append(password);
    root.append(l1, l2);
  } else root.append(h("p", "note", "Showroom installation: no login is asked. Anyone who reaches this page can do this."));
  if (message) root.append(h("p", message.cls, message.text));
  const row = h("div", "row");
  const no = h("button", "act", "CANCEL");
  no.type = "button";
  no.onclick = () => {
    asking = message = null;
    render();
  };
  const yes = h("button", `act ${stop ? "stop" : "start"}`, stop ? "STOP" : "START");
  yes.type = "button";
  yes.dataset.confirm = "1";
  yes.onclick = () => {
    if (login && (!user.value || !password.value)) return;
    yes.disabled = true;
    act(a, user?.value, password?.value);
  };
  row.append(no, yes);
  root.append(row);
}

function render() {
  if (!open) return;
  const d = describe(open, simulated ? null : snap);
  const p = box();
  p.replaceChildren();
  p.className = PLACES[open][0] < 960 ? "right" : "left";
  p.hidden = false;
  const x = h("button", "x", "✕");
  x.title = "close";
  x.onclick = close;
  p.append(x, h("h2", "", d.title));
  const pills = h("div", "pills");
  if (d.state.word) pills.append(h("span", `pill ${d.state.tone}`, d.state.word));
  if (d.trust) pills.append(h("span", `pill ${d.trust}`, d.trust.toUpperCase()));
  if (pills.children.length) p.append(pills);
  p.append(h("p", "", d.text));
  if (d.facts.length) {
    const dl = h("dl");
    for (const [k, v] of d.facts) dl.append(h("dt", "", k), h("dd", "", v));
    p.append(dl);
  }
  const acts = h("div", "acts");
  if (simulated) acts.append(h("p", "why", "Simulation: no installation is behind this picture, so there is nothing to stop or start."));
  else if (asking) confirm(asking, acts);
  else {
    for (const a of d.actions) {
      const b = h("button", `act ${a.verb}`, a.text);
      b.type = "button";
      b.onclick = () => {
        asking = a;
        message = null;
        render();
      };
      acts.append(b);
    }
    if (d.why) acts.append(h("p", "why", d.why));
    if (message) acts.append(h("p", message.cls, message.text));
  }
  if (acts.children.length) p.append(acts);
}

// update: a newer snapshot. The panel follows, unless a human is in the
// middle of the second click.
export function update(s) {
  snap = s;
  if (open && !asking) render();
}

export function init({ demo, refresh }) {
  simulated = demo;
  after = refresh ?? after;
  document.getElementById("svg").addEventListener("click", (e) => {
    const st = e.target.closest?.(".station");
    if (st) show(st.id.slice(3));
    else close();
  });
  addEventListener("keydown", (e) => e.key === "Escape" && close());
}
