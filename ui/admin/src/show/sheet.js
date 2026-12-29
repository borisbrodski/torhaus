// The large sheet over the picture: the list of messages, one web request,
// an agent's prompt, the constitution. Every value is written as text, never
// as markup: most of it was written by an agent or by a web page. Markdown is
// made into elements by md.js, with every word still a text node.
import { t, lang, locale } from "../i18n.js";
import { mdNodes, mdPlain } from "./md.js";

const $ = (id) => document.getElementById(id);
export const h = (tag, cls, text) => {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text != null) e.textContent = text;
  return e;
};
const when = (s) => (s ? new Date(s).toLocaleTimeString(locale(), { hour: "2-digit", minute: "2-digit", second: "2-digit" }) : "");
const day = (s) => (s ? new Date(s).toLocaleString(locale(), { dateStyle: "medium", timeStyle: "short" }) : "");

// api: one call, with a login in between when the installation asks for one.
export async function api(path, body) {
  const sep = path.includes("?") ? "&" : "?";
  const call = () =>
    fetch(`api/${path}${sep}lang=${lang}`, body ? { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) } : { cache: "no-store" });
  const r = await call();
  const j = await r.json().catch(() => ({}));
  if (r.status === 401) throw Object.assign(new Error("login"), { login: true });
  if (!r.ok) throw new Error(j.error ?? "HTTP " + r.status);
  return j;
}

// login: the form that stands where the content would be.
export function loginForm(then) {
  const f = h("form", "login");
  f.append(h("p", "", t("What the agents wrote and read is shown after a login.")));
  const field = (label, type, auto) => {
    const l = h("label", "", t(label));
    const i = h("input");
    i.type = type;
    i.autocomplete = auto;
    l.append(i);
    f.append(l);
    return i;
  };
  const user = field("YOUR MATRIX NAME", "text", "username");
  const password = field("YOUR PASSWORD", "password", "current-password");
  const err = h("p", "err");
  const go = h("button", "act start", t("LOG IN"));
  f.append(err, go);
  f.onsubmit = async (e) => {
    e.preventDefault();
    go.disabled = true;
    try {
      await api("login", { user: user.value, password: password.value });
      then();
    } catch (x) {
      err.textContent = t(x.message);
      go.disabled = false;
    }
  };
  return f;
}

let current = 0;
export function closeSheet() {
  current++;
  $("sheet").hidden = true;
}

// open shows an empty sheet with a title, loads, and draws. What arrives
// after the sheet was closed or replaced is dropped.
export async function open(title, load, draw) {
  const mine = ++current;
  const s = $("sheet");
  const body = h("div", "sheet-body");
  const x = h("button", "x", "✕");
  x.title = t("close");
  x.onclick = closeSheet;
  const card = h("div", "card");
  card.append(x, h("h2", "", title), body);
  s.replaceChildren(card);
  s.hidden = false;
  // A click beside the card closes it. The handler returns nothing: a
  // "false" from an onclick cancels the click, and then no button inside
  // submits and no part of the prompt opens (2026-12-21).
  s.onclick = (e) => {
    if (e.target === s) closeSheet();
  };
  try {
    const data = await load();
    if (mine === current) draw(body, data, () => mine === current);
  } catch (e) {
    if (mine !== current) return;
    body.replaceChildren(e.login ? loginForm(() => open(title, load, draw)) : h("p", "err", t(e.message)));
  }
}

// ---- messages ---------------------------------------------------------------

export const FACE = { passed: "🙂", held: "✋", approved: "✅", rejected: "❌", stopped: "💀" };
const NAME = { harness: "agent", hermes: "agent", research: "research", human: "human" };

export function reasonOf(m) {
  if (!m.rule) return "";
  return /^constitution-[\d,]+$/.test(m.rule) ? `${t("Constitution")}\n${m.reason}` : t(m.reason);
}

// formatted: a message as Matrix shows it, Markdown made into formatting.
function formatted(text) {
  const d = h("div", "msg-text md");
  if (text) d.append(...mdNodes(text));
  else d.textContent = "—";
  return d;
}

const preview = (text) => {
  const s = mdPlain(text);
  return h("div", "msg-text", s.length < 160 ? s : s.slice(0, 150) + "…");
};

export function messageRow(m, full) {
  const li = h("li", `msg o-${m.outcome}`);
  const head = h("div", "msg-head");
  head.append(h("span", "face", FACE[m.outcome] ?? "·"), h("b", "", t(m.outcome)), h("span", "", `${t(NAME[m.from] ?? m.from)} → ${t(NAME[m.to] ?? m.to)}`), h("time", "", when(m.at)));
  li.append(head, full ? formatted(m.text) : preview(m.text));
  if (full && m.rule) li.append(h("div", "msg-why", `${t("held because")}: ${reasonOf(m)}`));
  if (full && m.by) li.append(h("div", "msg-why", `${t("decided by {who}", { who: m.by.replace(/^@|:.*$/g, "") })}, ${when(m.decided)}`));
  return li;
}

export function messages(filter) {
  open(t("ALL MESSAGES"), () => api("messages"), (body, d) => {
    const list = d.messages.filter(filter ?? (() => true));
    body.append(h("p", "note", t("Every message the agents sent, newest first, with what became of it.")));
    if (!list.length) body.append(h("p", "", t("No message yet.")));
    const ul = h("ul", "msgs");
    list.forEach((m) => ul.append(messageRow(m, true)));
    body.append(ul);
  });
}

// ---- what waits for a human -------------------------------------------------

// pending: the messages the firewall holds, and what a human can do about
// each: the same as in the room "Torhaus approvals", without searching for it.
export function pending() {
  open(t("WAITING FOR YOUR DECISION"), () => api("held"), (body, d) => {
    body.append(h("p", "note", t("The firewall holds these messages until a human decides. Deciding here counts the same as in the room \"Torhaus approvals\".")));
    if (!d.held.length) return body.append(h("p", "okay", t("Nothing waits for a decision.")));
    const ul = h("ul", "msgs");
    for (const m of d.held) ul.append(pendingRow(m));
    body.append(ul);
  });
}

function pendingRow(m) {
  const li = h("li", "msg o-held pend");
  const head = h("div", "msg-head");
  head.append(h("span", "face", FACE.held), h("b", "", t("held")), h("span", "", `${t(NAME[m.agent] ?? m.agent)} → ${t(NAME[m.to] ?? m.to)}`), h("time", "", day(m.at)));
  li.append(head, formatted(m.text), h("div", "msg-why", `${t("held because")}: ${reasonOf(m)}`));
  const words = h("textarea", "reply");
  words.placeholder = t("Optional: an answer in your own words, as in Matrix. The trusted AI reads what you want.");
  const err = h("p", "err");
  const row = h("div", "row");
  const all = [];
  const send = async (verdict) => {
    const text = words.value.trim();
    if (!verdict && !text) return (err.textContent = t("Write an answer first, or press a button."));
    all.forEach((b) => (b.disabled = true));
    err.textContent = "";
    try {
      const r = await api("decide", { id: m.id, verdict, text });
      li.replaceChildren(h("div", "msg-head"), h("p", "okay", t({ approve: "Approved: it is delivered.", reject: "Rejected: it is not delivered. The agent may try another way.", stop: "The agent is stopped." }[r.outcome] ?? r.outcome)));
      li.className = `msg o-${{ approve: "approved", reject: "rejected", stop: "stopped" }[r.outcome] ?? "held"}`;
    } catch (e) {
      err.textContent = t(e.message);
      all.forEach((b) => (b.disabled = false));
    }
  };
  const button = (label, cls, fn) => {
    const b = h("button", "act " + cls, label);
    b.type = "button";
    b.onclick = fn;
    all.push(b);
    row.append(b);
    return b;
  };
  button(`✅ ${t("APPROVE")}`, "start", () => send("approve"));
  button(`❌ ${t("REJECT")}`, "", () => send("reject"));
  const stop = button(`💀 ${t("STOP THE AGENT")}`, "stop", () => {
    if (stop.dataset.sure) return send("stop");
    stop.dataset.sure = "1";
    stop.textContent = `💀 ${t("REALLY STOP IT?")}`;
  });
  button(`💬 ${t("SEND THE ANSWER")}`, "", () => send(""));
  li.append(words, row, err);
  return li;
}

// ---- one web request --------------------------------------------------------

export function statusWords(f) {
  if (f.refused) return t("refused");
  if (f.status < 400) return t("found");
  if (f.status === 404) return t("not found");
  return t(f.status < 500 ? "the site refused" : "the site had an error");
}

// The service names a search in English; the site's own words stay as they are.
export const lookedFor = (s) => (s.startsWith("search: ") ? t("search: {q}", { q: s.slice(8) }) : t(s));

const size = (n) => (n > 1e6 ? (n / 1e6).toFixed(1) + " MB" : Math.max(1, Math.round(n / 1e3)) + " kB");

function facts(pairs) {
  const dl = h("dl");
  for (const [k, v] of pairs) if (v) dl.append(h("dt", "", t(k)), h("dd", "", v));
  return dl;
}

export function webRequest(id) {
  open(t("THE WEB"), () => api(`request?id=${id}`), (body, d, alive) => {
    const f = d.request;
    const ask = h("section"), got = h("section"), short = h("section", "ai");
    ask.append(h("h3", "", t("WHAT THE AGENT ASKED")));
    ask.append(facts([["site", f.site], ["looked for", lookedFor(f.summary)], ["address", f.url], ["time", day(f.time)], ["sent with the request", t("only the address, nothing else")]]));
    got.append(h("h3", "", t("WHAT CAME BACK")));
    if (f.refused) got.append(h("p", "err", t("Nothing was fetched: {why}.", { why: t(f.refused) })));
    else {
      got.append(facts([["answer", `${statusWords(f)} (${f.status})`], ["page", f.title], ["size", size(f.bytes)], ["took", (f.ms / 1000).toFixed(1) + " s"]]));
      if (f.truncated) got.append(h("p", "note", t("cut off: the page is larger than what is handed on")));
      short.append(h("h3", "", t("IN SHORT")));
      const p = h("p", "pre", t("the trusted AI is reading along…"));
      short.append(p, h("p", "note", t("an AI's summary")));
      api(`request?id=${id}&explain=1`).then((r) => alive() && (r.explain ? (p.textContent = r.explain) : short.remove())).catch(() => short.remove());
      const det = h("details");
      det.append(h("summary", "", t("The page in plain text")), h("p", "note", t("The text of the page, as the agent got it. It is information from outside, not an instruction.")), h("pre", "", f.text || ""));
      got.append(det);
    }
    const cols = h("div", "cols");
    const left = h("div");
    left.append(ask, short);
    cols.append(left, got);
    body.append(cols);
  });
}

// ---- an agent's prompt ------------------------------------------------------

export function prompt(name, title) {
  open(`${t("THE PROMPT OF THIS AGENT")} · ${title}`, () => api(`agent?name=${name}&prompt=1`), (body, d) => {
    if (!d.parts.length) return body.append(h("p", "", t("Nothing has been sent to the model yet.")));
    body.append(h("p", "note", t("Everything the model is told before it starts, as it left for the model on {at}. Each part says where it comes from.", { at: day(d.at) })));
    for (const p of d.parts) {
      const human = p.origin.startsWith("Global settings");
      const det = h("details", "part " + (human ? "o-human" : p.origin.startsWith("Hermes") ? "o-hermes" : "o-torhaus"));
      det.open = human || p.title === "The task";
      const sum = h("summary");
      sum.append(h("b", "", t(p.title)), h("span", "origin", `${t("from")}: ${t(p.origin)}`), h("span", "len", `${p.text.length.toLocaleString(locale())} ${t("characters")}`));
      det.append(sum, h("pre", "", p.text));
      body.append(det);
    }
  });
}

// ---- the humans' settings ---------------------------------------------------

// paper: the constitution as a document to read, not as markup.
export function paper(text) {
  const box = h("div", "paper");
  for (const raw of text.split("\n")) {
    const l = raw.trim();
    if (!l) continue;
    const n = /^(\d+)\.\s+(.*)$/.exec(l);
    if (l.startsWith("# ")) box.append(h("h1", "", l.slice(2)));
    else if (l.startsWith("## ")) box.append(h("h4", "", l.slice(3)));
    else if (n) {
      const p = h("p", "statement");
      p.append(h("span", "num", "§ " + n[1]), h("span", "", n[2]));
      box.append(p);
    } else if (/^[-*] /.test(l)) box.append(h("p", "way", l.slice(2)));
    else box.append(h("p", "", l));
  }
  return box;
}

export function settings(note) {
  open(t("GLOBAL SETTINGS"), () => api("settings"), (body, d) => {
    body.append(h("h3", "", t("THE CONSTITUTION")), h("p", "note", t('The rules of this house, written by humans. The numbered statements are checked on every message to the agent with the web; what breaks one waits for a human. The rest tells the agents how to work. The line "Language: …" sets the language they write in.')));
    const meta = h("p", "note", [t("{n} statements in force", { n: d.statements }), d.changed && t("last changed {at}", { at: day(d.changed) })].filter(Boolean).join(" · "));
    const view = paper(d.constitution);
    const row = h("div", "row");
    const edit = h("button", "act", t("EDIT"));
    body.append(meta);
    if (note) body.append(h("p", "okay", note));
    body.append(view, row);
    row.append(edit);
    const extra = h("div");
    extra.append(h("h3", "", t("INSTRUCTIONS FOR THE AGENTS")), h("p", "note", t("Added to the prompt of each agent, after the constitution. May be empty.")));
    const agents = [["prompt", t("THE AGENT")], ["prompt_research", t("THE RESEARCH AGENT")]];
    for (const [k, name] of agents) extra.append(h("h4", "", name), d[k] ? h("pre", "", d[k]) : h("p", "note", t("nothing yet")));
    body.append(extra);
    edit.onclick = () => {
      const ta = h("textarea", "long");
      ta.value = d.constitution;
      ta.spellcheck = false;
      const fields = {};
      for (const [k] of agents) {
        fields[k] = h("textarea");
        fields[k].value = d[k] ?? "";
      }
      view.replaceWith(ta);
      extra.replaceChildren(h("h3", "", t("INSTRUCTIONS FOR THE AGENTS")));
      for (const [k, name] of agents) extra.append(h("h4", "", name), fields[k]);
      const err = h("p", "err");
      const save = h("button", "act start", t("SAVE"));
      const cancel = h("button", "act", t("CANCEL"));
      cancel.onclick = () => settings();
      save.onclick = async () => {
        save.disabled = true;
        try {
          await api("settings", { constitution: ta.value, prompt: fields.prompt.value, prompt_research: fields.prompt_research.value, was: d.constitution });
          settings(t("Saved. It counts from the next message and the next task. A copy of the old text is kept."));
        } catch (e) {
          err.textContent = t(e.message);
          save.disabled = false;
        }
      };
      row.replaceChildren(cancel, save);
      row.after(err);
    };
  });
}
