// The show view. It draws what the installation reports and nothing else:
// every packet that moves is an event from the parts' own records, and when
// the page plays a scripted run instead, it says SIMULATION for as long as it
// does.
import "./show.css";
import { scene } from "./art.js";
import { legs, pathOf, say, tag, tone, demoScript, modelTitle, PLACES } from "./logic.js";
import * as panel from "./panel.js";
import { t as tr, lang, locale, switchTo } from "../i18n.js";

const NS = "http://www.w3.org/2000/svg";
const $ = (id) => document.getElementById(id);
document.getElementById("scene").innerHTML = scene();
const svg = $("svg");
const packets = $("packets");
const COLOR = { human: "#ffcf7a", harness: "#a58bff", research: "#f08cff", judge: "#3de0c2", ok: "#4ade80", held: "#ffb020", bad: "#ff4d4d" };
const SPEED = 330; // pixels of the picture per second: slow enough to follow
const wait = (ms) => new Promise((r) => setTimeout(r, ms));
const el = (name, attrs = {}, parent) => {
  const e = document.createElementNS(NS, name);
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
  if (parent) parent.appendChild(e);
  return e;
};

// ---- packets ---------------------------------------------------------------

function makePacket(ev, small = false) {
  const g = el("g", { class: "packet" }, packets);
  const c = COLOR[tone(ev)] ?? "#9fc2ff";
  g.style.color = c;
  for (let i = 0; i < 5; i++) el("circle", { class: "trail", r: (small ? 4 : 7) - i, fill: c, opacity: 0.32 - i * 0.06 }, g);
  // The head is one group that is moved as a whole, so that what is inside
  // it can be animated without losing its place.
  const head = el("g", { class: "head" }, g);
  el("circle", { class: "halo", r: small ? 12 : 20, fill: c }, head);
  el("circle", { class: "orb", r: small ? 5 : 9, fill: "#fff", stroke: c, "stroke-width": small ? 3 : 5 }, head);
  if (!small) el("text", { y: -22 }, head).textContent = tag(ev);
  return g;
}
const recolor = (g, c) => {
  g.style.color = c;
  g.querySelectorAll(".trail,.halo").forEach((n) => n.setAttribute("fill", c));
  g.querySelector(".orb").setAttribute("stroke", c);
};

// travel moves a packet along a list of corners, its trail behind it.
function travel(g, pts) {
  const path = el("path", { d: pathOf(pts), fill: "none" });
  const len = path.getTotalLength();
  const dur = Math.max(450, (len / SPEED) * 1000);
  const trail = [...g.querySelectorAll(".trail")];
  const head = [g.querySelector(".head")];
  return new Promise((done) => {
    const t0 = performance.now();
    const step = (now) => {
      const k = Math.min(1, (now - t0) / dur);
      const e = k < 0.5 ? 2 * k * k : 1 - Math.pow(-2 * k + 2, 2) / 2;
      const p = path.getPointAtLength(e * len);
      head.forEach((n) => n.setAttribute("transform", `translate(${p.x} ${p.y})`));
      trail.forEach((n, i) => {
        const q = path.getPointAtLength(Math.max(0, e * len - (i + 1) * 13));
        n.setAttribute("transform", `translate(${q.x} ${q.y})`);
      });
      if (k < 1) requestAnimationFrame(step);
      else done();
    };
    requestAnimationFrame(step);
  });
}

const lit = new Map(); // conduit -> how many packets are on it
function light(pts, on) {
  // A leg is one conduit or two joined; light whatever it covers.
  document.querySelectorAll(".conduit-flow").forEach((c) => {
    const d = c.getAttribute("d");
    const fwd = pathOf(pts).includes(d.slice(1)) || d.includes(pathOf(pts).slice(1));
    const back = pathOf([...pts].reverse()).includes(d.slice(1)) || d.includes(pathOf([...pts].reverse()).slice(1));
    if (!fwd && !back) return;
    const n = (lit.get(c) ?? 0) + (on ? 1 : -1);
    lit.set(c, n);
    c.classList.toggle("on", n > 0);
    if (on) c.classList.toggle("back", back && !fwd);
  });
}
async function run(g, pts) {
  light(pts, true);
  await travel(g, pts);
  light(pts, false);
}

function flash(id, text, t, ms = 1500) {
  const n = $(id);
  if (!n) return;
  n.textContent = text;
  n.setAttribute("class", `${n.classList.contains("small") ? "verdict small" : "verdict"} show t-${t}`);
  clearTimeout(n._t);
  n._t = setTimeout(() => n.classList.remove("show"), ms);
}
function pulse(station, cls, ms) {
  const n = $("st-" + station);
  if (!n) return;
  n.classList.add(cls);
  clearTimeout(n["_" + cls]);
  n["_" + cls] = setTimeout(() => n.classList.remove(cls), ms);
}

// ---- the holding bay -------------------------------------------------------

const parked = new Map(); // event id -> packet waiting for a human
function slot(i) {
  return [866 + 14, 612 + 22 + i * 40];
}
function repark() {
  let i = 0;
  for (const g of parked.values()) {
    const [x, y] = slot(i++);
    place(g, x, y);
    const t = g.querySelector("text");
    t.setAttribute("x", 22);
    t.setAttribute("y", 6);
    t.style.textAnchor = "start";
  }
  $("bay").classList.toggle("has", parked.size > 0);
  const h = $("held");
  h.hidden = parked.size === 0;
  h.textContent = parked.size === 1 ? tr("1 HELD FOR A HUMAN") : tr("{n} HELD FOR A HUMAN", { n: parked.size });
}
function place(g, x, y) {
  g.querySelector(".head").setAttribute("transform", `translate(${x} ${y})`);
  g.querySelectorAll(".trail").forEach((n) => n.setAttribute("transform", `translate(${x} ${y})`));
}
function park(ev, g) {
  g ??= makePacket(ev);
  recolor(g, COLOR.held);
  g.classList.add("parked");
  g.querySelectorAll(".trail").forEach((n) => n.setAttribute("opacity", 0));
  parked.set(ev.id, g);
  repark();
}
function unpark(id) {
  const g = parked.get(id);
  if (!g) return null;
  parked.delete(id);
  g.classList.remove("parked");
  const t = g.querySelector("text");
  t.setAttribute("x", 0);
  t.setAttribute("y", -22);
  t.style.textAnchor = "middle";
  g.querySelectorAll(".trail").forEach((n, i) => n.setAttribute("opacity", 0.32 - i * 0.06));
  repark();
  return g;
}

// ---- what each event looks like --------------------------------------------

const thinking = new Map(); // call id -> stop()
const WALL = PLACES.wall;

async function check(result) {
  pulse("wall", "scanning", 650);
  await wait(650);
  const [cls, text, t] = { ok: ["v-ok", "CLEAR", "ok"], held: ["v-held", "HELD", "held"], bad: ["v-bad", "REJECTED", "bad"] }[result];
  pulse("wall", cls, 1400);
  flash("verdict", tr(text), t);
  if (result !== "ok") pulse("wall", "flare", 2200);
  await wait(350);
}

async function play(ev) {
  const L = legs(ev);
  if (ev.kind === "task" || (ev.kind === "message" && ev.outcome === "passed")) {
    const g = makePacket(ev);
    await run(g, L[0]);
    await check("ok");
    await run(g, L[1]);
    if (ev.kind === "task") setWorking("harness", true);
    g.remove();
  } else if (ev.kind === "message" && ev.outcome === "held") {
    const g = makePacket({ ...ev, outcome: "passed" });
    await run(g, L[0]);
    await check("held");
    park(ev, g);
  } else if (ev.kind === "message" && ev.outcome === "approved") {
    const g = unpark(ev.id) ?? makePacket(ev);
    recolor(g, COLOR.ok);
    place(g, WALL[0], WALL[1]);
    pulse("wall", "v-ok", 1400);
    flash("verdict", tr("APPROVED"), "ok");
    await wait(700);
    await run(g, L[1]);
    g.remove();
  } else if (ev.kind === "message" && ev.outcome === "rejected") {
    const g = unpark(ev.id) ?? makePacket(ev);
    recolor(g, COLOR.bad);
    place(g, WALL[0], WALL[1]);
    pulse("wall", "v-bad", 1600);
    pulse("wall", "flare", 2200);
    flash("verdict", tr("REJECTED"), "bad");
    g.classList.add("burn");
    await wait(950);
    g.remove();
  } else if (ev.kind === "think") {
    if (ev.outcome === "start") startThinking(ev);
    else thinking.get(ev.from + ev.id)?.();
  } else if (ev.kind === "fetch") {
    const g = makePacket(ev);
    await run(g, L[0]);
    if (ev.outcome === "ok") {
      pulse("lockWeb", "open", 2600);
      pulse("web", "busy", 2400);
    } else {
      pulse("lockWeb", "deny", 2200);
      flash("note-lockWeb", tr("BLOCKED"), "bad", 2200);
      await wait(700);
    }
    await run(g, L[1]);
    g.remove();
  } else if (ev.kind === "judge") {
    // The human's reply goes up the trusted line to the trusted model, and
    // what that model made of it comes back down.
    const g = makePacket(ev);
    await run(g, L[0]);
    pulse("judge", "busy", 3600);
    await run(g, L[1]);
    pulse("trusted", "busy", 1500);
    await wait(900);
    await run(g, L[2]);
    flash("note-judge", tr((ev.outcome || "unclear").toUpperCase()), ev.outcome === "approve" ? "ok" : ev.outcome === "reject" || ev.outcome === "stop" ? "bad" : "judge", 3200);
    await run(g, L[3]);
    g.remove();
  } else if (ev.kind === "start") {
    setWorking(ev.from, true);
  } else if (ev.kind === "done") {
    setWorking(ev.from, false);
  } else if (ev.kind === "agent") {
    $("st-" + ev.from)?.classList.toggle("stopped", ev.outcome === "stopped");
    chip(ev.from);
  }
}

// An agent thinking is a call that lasts: small pulses go out through the
// airlock and come back, for as long as the call is open.
function startThinking(ev) {
  const key = ev.from + ev.id;
  if (thinking.has(key)) return;
  let on = true;
  const [out, back] = legs(ev);
  const stop = () => {
    on = false;
    thinking.delete(key);
    if (![...thinking.keys()].length) {
      $("st-model").classList.remove("busy");
      $("st-lockModel").classList.remove("open");
    }
  };
  thinking.set(key, stop);
  setTimeout(stop, 15 * 60 * 1000);
  setWorking(ev.from, true);
  $("st-model").classList.add("busy");
  $("st-lockModel").classList.add("open");
  (async () => {
    let first = true;
    while (on) {
      const g = makePacket(ev, !first);
      first = false;
      await run(g, out);
      if (on) await wait(250);
      await run(g, back);
      g.remove();
      await wait(200);
    }
  })();
}

// ---- who is working ---------------------------------------------------------

const working = { harness: false, research: false };
function chip(name) {
  const n = $("st-" + name);
  if (!n) return;
  const stopped = n.classList.contains("stopped");
  n.classList.toggle("working", working[name] && !stopped);
  n.querySelector(".chip text").textContent = tr(stopped ? "STOPPED" : working[name] ? "WORKING" : "STANDBY");
}
function setWorking(name, on) {
  if (!(name in working)) return;
  working[name] = on;
  chip(name);
}

// ---- words ------------------------------------------------------------------

function caption(ev) {
  const text = say(ev);
  if (!text) return;
  const line = $("line");
  if (text === line.textContent) return;
  // An agent thinking, starting or finishing is said, but it does not push a
  // sentence about a message off the screen before it can be read.
  const quiet = ev.kind === "think" || ev.kind === "start" || ev.kind === "done";
  if (quiet && line.dataset.real && Date.now() - Number(line.dataset.ms) < 7000) return;
  if (line.textContent && line.dataset.real) {
    const li = document.createElement("li");
    li.innerHTML = `<time>${line.dataset.at}</time>`;
    li.append(line.textContent);
    $("log").prepend(li);
    while ($("log").children.length > 2) $("log").lastChild.remove();
  }
  line.textContent = text;
  line.dataset.real = "1";
  line.dataset.ms = Date.now();
  line.dataset.at = new Date().toLocaleTimeString(locale(), { hour: "2-digit", minute: "2-digit", second: "2-digit" });
  const t = tone(ev);
  line.className = `fresh ${["held", "bad", "ok"].includes(t) ? "tone-" + t : ""}`;
  void line.offsetWidth;
}

// Events are shown one after the other with a short gap, so that what is said
// and what moves belong together. A long task does not hold the queue: its
// packets travel while the next sentence appears.
const queue = [];
let draining = false;
async function drain() {
  if (draining) return;
  draining = true;
  while (queue.length) {
    const ev = queue.shift();
    caption(ev);
    play(ev).catch(() => {});
    const quiet = ev.kind === "think" || ev.kind === "start" || ev.kind === "done";
    await wait(queue.length > 6 ? 250 : quiet ? 500 : 1500);
  }
  draining = false;
}
const show = (evs) => {
  queue.push(...evs);
  drain();
};

// ---- where the events come from --------------------------------------------

const mode = (cls, text) => {
  $("mode").className = "mode " + cls;
  $("mode").textContent = tr(text);
};
// The frame around the picture is in the page itself; here it gets its words.
document.documentElement.lang = lang;
document.querySelectorAll("[data-t]").forEach((n) => (n.textContent = tr(n.dataset.t)));
document.querySelectorAll("[data-lang]").forEach((n) => {
  n.classList.toggle("on", n.dataset.lang === lang);
  n.addEventListener("click", () => switchTo(n.dataset.lang));
});
const demo = new URLSearchParams(location.search).has("demo");

async function live() {
  let after = -1;
  for (;;) {
    try {
      const r = await fetch(`api/flow?after=${after < 0 ? 1e15 : after}`, { cache: "no-store" });
      const j = await r.json();
      if (after >= 0 && j.head < after) after = 0; // the service restarted
      else if (after < 0) after = j.head;
      if (j.events.length) {
        after = j.events.at(-1).seq;
        show(j.events);
      }
      mode("live", "LIVE");
    } catch {
      mode("lost", "NO CONNECTION");
    }
    await wait(700);
  }
}

const PARTS = { edge: "gate", "harness-proxy": "wall", gateway: "lockModel", fetch: "lockWeb", "trusted-gateway": "judge", watchman: "watch", harness: "harness", research: "research", model: "model", "trusted-model": "trusted" };
let again = () => {};
async function state() {
  for (;;) {
    try {
      const snap = await (await fetch("api/snapshot", { cache: "no-store" })).json();
      panel.update(snap);
      const seen = new Set();
      for (const n of snap.nodes ?? []) {
        const st = PARTS[n.id];
        if (!st) continue;
        seen.add(st);
        const node = $("st-" + st);
        node.classList.toggle("is-down", !["up", "halted", "unknown"].includes(n.state));
        // An inference service is named by what it says it serves.
        if (n.trust && modelTitle(n)) node.querySelector(".st-title").textContent = modelTitle(n);
        if (n.agent) {
          node.classList.toggle("stopped", n.state === "halted");
          if (n.activity) working[st] = n.activity === "busy";
          chip(st);
        }
      }
      for (const st of ["lockWeb", "judge", "trusted", "research"]) if (!seen.has(st)) $("st-" + st).classList.add("is-down");
      // Messages that were already waiting when the page opened.
      const mine = (snap.events ?? []).filter((e) => e.source === "harness-proxy" && e.kind === "held" && e.id);
      const waiting = new Set(mine.map((e) => e.id));
      const agentsRoom = snap.rooms?.agents;
      for (const e of mine) {
        if (parked.has(e.id) || queue.some((q) => q.id === e.id)) continue;
        const from = e.who?.startsWith("@agent-research") ? "research" : "harness";
        const to = from === "research" ? "harness" : e.room === agentsRoom ? "research" : "human";
        park({ kind: "message", from, to, outcome: "held", id: e.id });
      }
      for (const id of [...parked.keys()]) if (!waiting.has(id) && !queue.some((q) => q.id === id)) setTimeout(() => !queue.some((q) => q.id === id) && unpark(id)?.remove(), 4000);
    } catch {
      /* the flow loop reports a lost connection */
    }
    await new Promise((r) => {
      again = r;
      setTimeout(r, 2500);
    });
  }
}

function simulate() {
  mode("sim", "SIMULATION · NOT LIVE DATA");
  const script = demoScript();
  const loop = () => {
    for (const ev of script) setTimeout(() => show([ev]), ev.at * 1000);
    setTimeout(loop, (script.at(-1).at + 8) * 1000);
  };
  loop();
}

panel.init({ demo, refresh: () => setTimeout(() => again(), 900) });
if (demo) simulate();
else {
  live();
  state();
}
setInterval(() => ($("clock").textContent = new Date().toLocaleTimeString(locale())), 1000);

// ---- the sky: slow dust, and embers off the wall ----------------------------

const sky = $("sky");
const ctx = sky.getContext("2d");
const dust = Array.from({ length: 90 }, () => ({ x: Math.random(), y: Math.random(), r: Math.random() * 1.4 + 0.3, v: Math.random() * 0.006 + 0.002 }));
const embers = Array.from({ length: 36 }, () => ({ x: 0, y: 2, a: 0 }));
function paint() {
  const w = (sky.width = sky.clientWidth), h = (sky.height = sky.clientHeight);
  // The picture is fitted into the stage; embers have to rise from where the
  // wall really is on the screen.
  const box = svg.getBoundingClientRect(), stage = sky.getBoundingClientRect();
  const k = Math.min(box.width / 1920, box.height / 1080);
  const ox = box.left - stage.left + (box.width - 1920 * k) / 2, oy = box.top - stage.top + (box.height - 1080 * k) / 2;
  ctx.clearRect(0, 0, w, h);
  for (const d of dust) {
    d.x = (d.x + d.v / 60) % 1;
    ctx.fillStyle = `rgba(140,180,255,${0.12 + d.r * 0.12})`;
    ctx.beginPath();
    ctx.arc(d.x * w, d.y * h, d.r * 1.2, 0, 7);
    ctx.fill();
  }
  for (const e of embers) {
    if (e.a <= 0) Object.assign(e, { x: 780 + (Math.random() - 0.5) * 130, y: 300 + Math.random() * 30, a: 1, vx: (Math.random() - 0.5) * 0.5, vy: 0.5 + Math.random() * 0.9 });
    e.x += e.vx;
    e.y -= e.vy;
    e.a -= 0.008;
    ctx.fillStyle = `rgba(255,${150 + Math.random() * 80},60,${Math.max(0, e.a)})`;
    ctx.beginPath();
    ctx.arc(ox + e.x * k, oy + e.y * k, 1.8 * k, 0, 7);
    ctx.fill();
  }
  requestAnimationFrame(paint);
}
paint();
