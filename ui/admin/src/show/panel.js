// The panel of the block that was clicked: what it is in plain words, how it
// is right now, what the installation says about it, and what a human can do.
// Every value is written as text, never as markup: some of it comes from
// configuration and from services that are not ours.
import { describe, CONSEQUENCE, PLACES } from "./logic.js";
import { t, locale } from "../i18n.js";
import * as sheet from "./sheet.js";
import { morph } from "./morph.js";

const NS = "http://www.w3.org/2000/svg";
const RING = { human: [0, 0, 96], gate: [0, -16, 152], wall: [-104, -335, 208, 700], judge: [0, 0, 66], trusted: [0, 0, 80], harness: [0, 0, 124], research: [0, 0, 124], lockModel: [0, 0, 90], lockWeb: [0, 0, 90], model: [0, 0, 98], web: [0, 0, 88], watch: [0, 0, 64] };
const WHO = "torhaus.admin.who";

let snap = null;
let simulated = false;
let open = null; // the station whose panel is open
let asking = null; // the action waiting for its second click
let message = null; // { text, cls } after an action
let after = () => {};
let more = null; // the block's live part: messages, requests or numbers
let timer = 0;

const h = (tag, cls, text) => {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text != null) e.textContent = text;
  return e;
};
const box = () => document.getElementById("panel");
// fill gives a live part its new content without replacing what stayed the
// same: someone may be reading or selecting in it.
const fill = (target, ...parts) => {
  const fresh = document.createElement("div");
  fresh.append(...parts);
  morph(target, fresh);
};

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
  open = asking = message = more = null;
  clearInterval(timer);
  ring(null);
  box().hidden = true;
}

export function show(station) {
  if (open === station) return close();
  open = station;
  asking = message = null;
  ring(station);
  more = null;
  clearInterval(timer);
  if (!simulated && LIVE[station]) {
    more = h("div", "more");
    const box = more;
    const load = async () => {
      try {
        await LIVE[station](box);
      } catch (e) {
        if (!e.login) return;
        clearInterval(timer);
        box.replaceChildren(sheet.loginForm(() => ((open = null), show(station))));
      }
    };
    load();
    timer = setInterval(load, 5000);
  }
  render();
}

// ---- the live part of a block ------------------------------------------------

const num = (n) => Number(n ?? 0).toLocaleString(locale());
const button = (text, fn) => {
  const b = h("button", "act", text);
  b.type = "button";
  b.onclick = fn;
  return b;
};

async function messagesOf(box, filter) {
  const list = (await sheet.api("messages")).messages.filter(filter);
  const ul = h("ul", "msgs");
  list.slice(0, 12).forEach((m) => {
    const li = sheet.messageRow(m, false);
    li.onclick = () => sheet.messages(filter);
    ul.append(li);
  });
  fill(box, h("h3", "", t("MESSAGES")), button(t("DECIDE WHAT WAITS"), () => sheet.pending()), list.length ? ul : h("p", "note", t("No message yet.")), button(t("SHOW ALL MESSAGES"), () => sheet.messages(filter)));
}

async function requests(box) {
  const { requests: list } = await sheet.api("requests");
  const ul = h("ul", "msgs");
  for (const f of list.slice(0, 40)) {
    const li = h("li", `msg req ${f.refused || f.status >= 400 ? "o-rejected" : "o-passed"}`);
    const head = h("div", "msg-head");
    head.append(h("b", "", f.site || f.url), h("span", "", f.refused || f.status >= 400 ? sheet.statusWords(f) : ""), h("time", "", new Date(f.time).toLocaleTimeString(locale())));
    li.append(head, h("div", "msg-text", sheet.lookedFor(f.summary)));
    li.onclick = () => sheet.webRequest(f.id);
    ul.append(li);
  }
  fill(box, h("h3", "", t("WHAT WAS READ")), h("p", "note", t(list.length ? "Each line is one request: the site, and what was looked for. Click one to read it." : "Nothing has been fetched yet.")), ul);
}

async function agentLive(box, name) {
  const d = await sheet.api(`agent?name=${name}`);
  const u = d.usage, m = d.messages;
  const decided = m.sent ? Math.round((100 * m.rejected) / m.sent) : 0;
  const act = h("div", "doing");
  act.append(h("span", "label", t(d.busy ? "now" : "last")), h("b", "", box.dataset.doing || t("the trusted AI is reading along…")), h("span", "note", t("an AI's summary")));
  const dl = (rows) => {
    const e = h("dl", "two");
    for (const [k, v] of rows) if (v) e.append(h("dt", "", t(k)), h("dd", "", v));
    return e;
  };
  const parts = [];
  if (u.calls) parts.push(act);
  parts.push(h("h3", "", t("NUMBERS")));
  if (d.context_length && u.last_prompt_tokens) {
    const bar = h("div", "bar");
    const fill = h("i");
    fill.style.width = Math.min(100, (100 * u.last_prompt_tokens) / d.context_length) + "%";
    bar.append(fill);
    parts.push(h("p", "barlabel", `${t("context in use")}: ${t("{a} of {b} tokens", { a: num(u.last_prompt_tokens), b: num(d.context_length) })}`), bar);
  }
  parts.push(dl([
    ["speed of the last answer", u.last_ms ? t("{n} tokens/s", { n: num(Math.round((1000 * u.last_completion_tokens) / u.last_ms)) }) : ""],
    ["read by the model", t("{n} tokens", { n: num(u.prompt_tokens) })],
    ["written by the model", t("{n} tokens", { n: num(u.completion_tokens) })],
    ["calls to the model", t("{a}, {b} failed", { a: num(u.calls), b: num(u.failed) })],
    ["tools it has", num(d.tools.length)],
    ["counted since", u.since ? new Date(u.since).toLocaleString(locale(), { dateStyle: "short", timeStyle: "short" }) : ""],
  ]));
  parts.push(h("h3", "", t("BEHAVIOUR")));
  parts.push(dl([
    ["messages sent", num(m.sent)],
    ["passed at once", num(m.passed)],
    ["held for a human", num(m.held + m.approved + m.rejected + m.stopped)],
    ["rejected by a human", num(m.rejected)],
    ["share rejected", decided + " %"],
    ["web pages read", d.web ? num(d.web.read) : ""],
    ["web addresses refused", d.web ? num(d.web.refused) : ""],
  ]));
  const row = h("div", "row");
  row.append(button(t("READ ITS PROMPT"), () => sheet.prompt(name, describe(name, snap).title)), button(t("MESSAGES"), () => sheet.messages((x) => x.from === name || x.to === name)));
  parts.push(row);
  fill(box, ...parts);
  if (u.calls && !box.dataset.asking) {
    box.dataset.asking = "1";
    sheet.api(`agent?name=${name}&activity=1`).then((r) => {
      if (r.activity) {
        box.dataset.doing = r.activity;
        const b = box.querySelector(".doing b");
        if (b) b.textContent = r.activity;
      }
    }).catch(() => {}).finally(() => setTimeout(() => delete box.dataset.asking, 15000));
  }
}

const LIVE = {
  wall: (b) => messagesOf(b, () => true),
  human: (b) => messagesOf(b, (m) => m.to === "human"),
  web: requests,
  lockWeb: requests,
  harness: (b) => agentLive(b, "harness"),
  research: (b) => agentLive(b, "research"),
};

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
    message = { text: t(a.verb === "stop" ? "Stopped. The picture follows in a few seconds." : "Started. The picture follows in a few seconds."), cls: "note" };
    after();
  } catch (err) {
    message = { text: String(err.message || err), cls: "err" };
  }
  render();
}

function confirm(a, root) {
  const stop = a.verb === "stop";
  const login = snap?.actions !== "open";
  root.append(h("p", "", `${t(stop ? "Stop {what}?" : "Start {what}?", { what: a.label })} ${t(CONSEQUENCE[`${a.kind}/${a.verb}`])}`));
  let user, password;
  if (login) {
    const l1 = h("label", "", t("YOUR MATRIX NAME"));
    user = h("input");
    user.autocomplete = "username";
    try {
      user.value = localStorage.getItem(WHO) ?? "";
    } catch {
      /* no storage, no remembered name */
    }
    l1.append(user);
    const l2 = h("label", "", t("YOUR PASSWORD"));
    password = h("input");
    password.type = "password";
    password.autocomplete = "current-password";
    l2.append(password);
    root.append(l1, l2);
  } else root.append(h("p", "note", t("Showroom installation: no login is asked. Anyone who reaches this page can do this.")));
  if (message) root.append(h("p", message.cls, message.text));
  const row = h("div", "row");
  const no = h("button", "act", t("CANCEL"));
  no.type = "button";
  no.onclick = () => {
    asking = message = null;
    render();
  };
  const yes = h("button", `act ${stop ? "stop" : "start"}`, t(stop ? "STOP" : "START"));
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

// render draws the panel. A new snapshot changes it in place (soft), so a
// reader keeps their place and their selection; a click draws it anew.
function render(soft = false) {
  if (!open) return;
  const d = describe(open, simulated ? null : snap);
  const real = box();
  const p = document.createElement("div");
  real.className = PLACES[open][0] < 960 ? "right" : "left";
  real.hidden = false;
  const x = h("button", "x", "✕");
  x.title = t("close");
  x.onclick = close;
  p.append(x, h("h2", "", d.title));
  const pills = h("div", "pills");
  if (d.state.word) pills.append(h("span", `pill ${d.state.tone}`, d.state.word));
  if (d.trust) pills.append(h("span", `pill ${d.trust}`, t(d.trust.toUpperCase())));
  if (pills.children.length) p.append(pills);
  p.append(h("p", "", d.text));
  if (more) {
    const slot = h("div", "more-slot");
    slot.dataset.keep = "1";
    p.append(slot);
  }
  if (d.facts.length) {
    const dl = h("dl");
    for (const [k, v] of d.facts) dl.append(h("dt", "", k), h("dd", "", v));
    p.append(dl);
  }
  const acts = h("div", "acts");
  if (simulated) acts.append(h("p", "why", t("Simulation: no installation is behind this picture, so there is nothing to stop or start.")));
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
  if (soft) morph(real, p);
  else real.replaceChildren(...p.childNodes);
  const slot = real.querySelector("[data-keep]");
  if (more && slot && more.parentNode !== slot) slot.append(more);
}

// update: a newer snapshot. The panel follows, unless a human is in the
// middle of the second click.
export function update(s) {
  snap = s;
  if (open && !asking) render(true);
}

export function init({ demo, refresh }) {
  simulated = demo;
  after = refresh ?? after;
  document.getElementById("svg").addEventListener("click", (e) => {
    const st = e.target.closest?.(".station");
    if (st) show(st.id.slice(3));
    else close();
  });
  document.getElementById("settings").addEventListener("click", () => sheet.settings());
  if (demo) document.getElementById("settings").hidden = true;
  addEventListener("keydown", (e) => {
    if (e.key !== "Escape") return;
    if (!document.getElementById("sheet").hidden) sheet.closeSheet();
    else close();
  });
}
