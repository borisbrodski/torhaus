import { useEffect, useRef, useState } from "react";
import { t, locale } from "../i18n.js";
import { address, toggled } from "./query.js";

const API = "/admin/api/log";
const LEVELS = ["error", "warn", "info"];

// Everything every part has written, newest first: by time, by part, by weight
// and by words. The search runs in the installation, over an index.
export default function Log({ origins: first, close }) {
  const [f, setF] = useState({ text: "", origins: first, levels: [], from: "", to: "" });
  const [events, setEvents] = useState(null);
  const [parts, setParts] = useState(first);
  const [more, setMore] = useState(false);
  const [error, setError] = useState(null);
  const [open, setOpen] = useState(null);
  const [live, setLive] = useState(true);
  const [login, setLogin] = useState(false);
  const newest = useRef(0);

  const ask = (page) =>
    fetch(address(API, f, page), { cache: "no-store" }).then(async (r) => {
      if (r.status === 401) {
        setLogin(true);
        throw new Error("login");
      }
      const j = await r.json().catch(() => ({}));
      if (!r.ok) throw new Error(j.error || "HTTP " + r.status);
      setParts((p) => [...new Set([...p, ...(j.origins ?? [])])].sort());
      return j.events;
    });

  // A new search a moment after the last key.
  useEffect(() => {
    let dead = false;
    const id = setTimeout(
      () =>
        ask({ limit: 200 })
          .then((es) => {
            if (dead) return;
            newest.current = es[0]?.id ?? 0;
            setEvents(es);
            setMore(es.length === 200);
            setError(null);
          })
          .catch((e) => !dead && setError(e.message)),
      f.text ? 200 : 0,
    );
    return () => {
      dead = true;
      clearTimeout(id);
    };
  }, [f, login]);

  // What came since, every few seconds, while the list looks at now.
  useEffect(() => {
    if (!live || f.to || login) return;
    const id = setInterval(() => {
      ask({ after: newest.current, limit: 500 })
        .then((es) => {
          if (!es.length) return;
          newest.current = es[0].id;
          setEvents((old) => [...es, ...(old ?? [])].slice(0, 5000));
        })
        .catch(() => {});
    }, 3000);
    return () => clearInterval(id);
  }, [f, live, login]);

  const older = () =>
    ask({ before: events[events.length - 1].id, limit: 200 })
      .then((es) => {
        setEvents([...events, ...es]);
        setMore(es.length === 200);
      })
      .catch((e) => setError(e.message));

  const day = (at) => new Date(at).toLocaleDateString(locale(), { weekday: "short", day: "numeric", month: "short" });
  let last = "";
  return (
    <div className="settings log">
      <div className="settings-head">
        <h2>{t("Event log")}</h2>
        <input className="log-text" type="search" autoFocus value={f.text} placeholder={t("Search: all words, or their beginnings")} onChange={(e) => setF({ ...f, text: e.target.value })} />
        <label>
          {t("from")} <input type="datetime-local" value={f.from} onChange={(e) => setF({ ...f, from: e.target.value })} />
        </label>
        <label>
          {t("to")} <input type="datetime-local" value={f.to} onChange={(e) => setF({ ...f, to: e.target.value })} />
        </label>
        <label className="log-live">
          <input type="checkbox" checked={live} onChange={(e) => setLive(e.target.checked)} /> {t("live")}
        </label>
        <button onClick={close}>{t("Close")}</button>
      </div>
      <div className="log-filters">
        {LEVELS.map((l) => (
          <button key={l} className={`chip lv-${l} ${f.levels.includes(l) ? "on" : ""}`} onClick={() => setF({ ...f, levels: toggled(f.levels, l) })}>
            {t(l)}
          </button>
        ))}
        <span className="log-gap" />
        {parts.map((o) => (
          <button key={o} className={`chip ${f.origins.includes(o) ? "on" : ""}`} onClick={() => setF({ ...f, origins: toggled(f.origins, o) })}>
            {o}
          </button>
        ))}
        {(f.origins.length > 0 || f.levels.length > 0 || f.text || f.from || f.to) && (
          <button className="chip clear" onClick={() => setF({ text: "", origins: [], levels: [], from: "", to: "" })}>
            {t("show all")}
          </button>
        )}
      </div>
      {login ? (
        <Login done={() => setLogin(false)} />
      ) : (
        <div className="log-body">
          {error && <p className="err">{t(error)}</p>}
          {events && events.length === 0 && <p className="muted">{t("Nothing matches.")}</p>}
          {(events ?? []).map((e) => {
            const d = day(e.at);
            const head = d !== last ? ((last = d), <h4 key={"d" + e.id}>{d}</h4>) : null;
            return [
              head,
              <div key={e.id} className={`log-row lv-${e.level} ${open === e.id ? "open" : ""}`} onClick={() => setOpen(open === e.id ? null : e.id)}>
                <time>{new Date(e.at).toLocaleTimeString(locale())}</time>
                <span className="log-origin">{e.origin}</span>
                <span className="log-event">{e.event}</span>
                <span className="log-words">{e.text}</span>
                {open === e.id && <pre onClick={(x) => x.stopPropagation()}>{pretty(e.raw)}</pre>}
              </div>,
            ];
          })}
          {more && <button onClick={older}>{t("older events")}</button>}
        </div>
      )}
    </div>
  );
}

function pretty(raw) {
  const i = raw.indexOf("{");
  try {
    return JSON.stringify(JSON.parse(raw.slice(i)), null, 2);
  } catch {
    return raw;
  }
}

function Login({ done }) {
  const [user, setUser] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState(null);
  const send = (e) => {
    e.preventDefault();
    fetch("/admin/api/login", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ user, password }) })
      .then((r) => (r.ok ? done() : r.json().then((j) => setError(j.error))))
      .catch((x) => setError(x.message));
  };
  return (
    <form className="log-login" onSubmit={send}>
      <p>{t("The log needs your Matrix name and password.")}</p>
      <input value={user} onChange={(e) => setUser(e.target.value)} placeholder={t("Your Matrix name")} autoComplete="username" />
      <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} placeholder={t("Your password")} autoComplete="current-password" />
      <button type="submit" disabled={!user || !password}>
        OK
      </button>
      {error && <p className="err">{t(error)}</p>}
    </form>
  );
}
