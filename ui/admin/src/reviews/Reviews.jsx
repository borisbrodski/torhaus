import { useEffect, useMemo, useState } from "react";
import { html as diffHtml } from "diff2html";
import "diff2html/bundles/css/diff2html.min.css";
import { t } from "../i18n.js";

const API = "/admin/api/reviews";
const WHO = "torhaus.admin.who";

// What waits for a human outside the rooms: pushes the git gateway holds and
// packages the mirror holds. Looking is free; every decision asks who decides.
export default function Reviews({ close }) {
  const [data, setData] = useState(null);
  const [error, setError] = useState(null);
  const [open, setOpen] = useState(null); // the push shown in full
  const [pkg, setPkg] = useState(null); // the package being decided

  const load = () =>
    fetch(API, { cache: "no-store" })
      .then((r) => (r.ok ? r.json() : Promise.reject(new Error("HTTP " + r.status))))
      .then((d) => {
        setData(d);
        setError(null);
      })
      .catch((e) => setError(e.message));
  useEffect(() => {
    load();
    const id = setInterval(load, 10000);
    return () => clearInterval(id);
  }, []);

  // With a review server, a push is read and decided there.
  const show = (id) => {
    const p = (data?.pushes ?? []).find((x) => x.id === id);
    if (data?.server && p?.review_url) window.open("/admin/api/reviews/open?at=" + encodeURIComponent(p.review_url), "_blank", "noopener");
    else setOpen(id);
  };

  const waiting = (data?.pushes ?? []).filter((p) => p.status === "held" || p.status === "reviewing");
  // A version that a later one took the place of is no review of its own: all
  // of them are one pull request.
  const others = (data?.pushes ?? []).filter((p) => !["held", "reviewing", "superseded"].includes(p.status));

  return (
    <div className="settings reviews">
      <div className="settings-head">
        <h2>{t("Reviews")}</h2>
        <span className="muted">{t("pushes and packages that wait for a human")}</span>
        <span className="settings-state">{error ? <span className="bad">{error}</span> : null}</span>
        <button onClick={close}>{t("Close")}</button>
      </div>
      {open ? (
        <PushView id={open} free={data?.open} close={() => { setOpen(null); load(); }} />
      ) : (
        <div className="reviews-body">
          {!data ? (
            <p className="muted">…</p>
          ) : (
            <>
              <section>
                <h3>{t("Reviews of pushes")}</h3>
                {data.server && (
                  <p>
                    <a className="act-open review-server" href="/admin/api/reviews/open" target="_blank" rel="noopener">
                      {t("Open the review server")}
                    </a>
                  </p>
                )}
                {!data.git ? (
                  <p className="muted">{t("This installation has no git gateway.")}</p>
                ) : waiting.length === 0 ? (
                  <p className="muted">{t("No push waits for a decision.")}</p>
                ) : (
                  <PushTable pushes={waiting} onOpen={show} />
                )}
                {data.git_error && <p className="settings-note err">{t(data.git_error)}</p>}
                {others.length > 0 && (
                  <>
                    <h4>{t("Earlier reviews")}</h4>
                    <PushTable pushes={others.slice(0, 30)} onOpen={show} />
                  </>
                )}
              </section>
              <section>
                <h3>{t("Packages")}</h3>
                {!data.mirror ? (
                  <p className="muted">{t("This installation has no package mirror.")}</p>
                ) : data.packages.length === 0 ? (
                  <p className="muted">{t("No package is held.")}</p>
                ) : (
                  <table className="reviews-table">
                    <thead>
                      <tr>
                        <th>{t("Kind")}</th>
                        <th>{t("Package")}</th>
                        <th>{t("Version")}</th>
                        <th>{t("Age")}</th>
                        <th>{t("Asked")}</th>
                        <th></th>
                      </tr>
                    </thead>
                    <tbody>
                      {data.packages.map((p) => (
                        <tr key={p.ecosystem + p.name + p.version}>
                          <td>{p.ecosystem}</td>
                          <td><code>{p.name}</code></td>
                          <td><code>{p.version}</code></td>
                          <td>{t("{n} days", { n: p.age_days })}</td>
                          <td>{p.asked}×</td>
                          <td><button onClick={() => setPkg(p)}>{t("Decide…")}</button></td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                )}
              </section>
            </>
          )}
        </div>
      )}
      {pkg && (
        <Decide
          title={t("Package {name}@{version}", { name: pkg.name, version: pkg.version })}
          note={t("It is {n} days old. Allowed, the mirror hands it out at once; refused, it is never held again.", { n: pkg.age_days })}
          withComment={false}
          open={data?.open}
          send={(allow, comment, user, password) =>
            post(API + "/package", { ecosystem: pkg.ecosystem, name: pkg.name, version: pkg.version, allow, user, password })
          }
          done={() => { setPkg(null); load(); }}
        />
      )}
    </div>
  );
}

function PushTable({ pushes, onOpen }) {
  return (
    <table className="reviews-table">
      <thead>
        <tr>
          <th>#</th>
          <th>{t("Version")}</th>
          <th>{t("Repository")}</th>
          <th>{t("Branch")}</th>
          <th>{t("Commits")}</th>
          <th>{t("Model")}</th>
          <th>{t("State")}</th>
          <th></th>
        </tr>
      </thead>
      <tbody>
        {pushes.map((p) => {
          const model = (p.comments ?? []).filter((c) => c.by === "model");
          const worst = model.some((c) => c.severity === "high") ? "high" : model.length ? "medium" : "";
          return (
            <tr key={p.id}>
              <td title={t("Push #{id}", { id: p.id })}>{p.review_no || "–"}</td>
              <td>{p.version || 1}</td>
              <td>{p.remote}</td>
              <td><code>{p.branch}</code></td>
              <td>
                {(p.commits ?? []).length}
                {p.commits?.[0] && <span className="muted"> · {p.commits[p.commits.length - 1].subject}</span>}
              </td>
              <td>
                {p.status === "reviewing" ? (
                  <span className="muted">{t("reading…")}</span>
                ) : model.length === 0 ? (
                  <span className="ok">{t("no concerns")}</span>
                ) : (
                  <span className={"sev-" + worst}>{model.length === 1 ? t("1 concern") : t("{n} concerns", { n: model.length })}</span>
                )}
              </td>
              <td><span className={"push-state st-" + p.status}>{t(p.status)}</span></td>
              <td><button onClick={() => onOpen(p.id)}>{t("Open")}</button></td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}

function PushView({ id, free, close }) {
  const [d, setD] = useState(null);
  const [error, setError] = useState(null);
  const [deciding, setDeciding] = useState(null); // true = allow, false = refuse
  const [side, setSide] = useState(false);
  const load = () =>
    fetch(API + "/push?id=" + id, { cache: "no-store" })
      .then((r) => (r.ok ? r.json() : Promise.reject(new Error("HTTP " + r.status))))
      .then(setD)
      .catch((e) => setError(e.message));
  useEffect(() => {
    load();
  }, [id]);
  const rendered = useMemo(
    () => (d?.diff ? diffHtml(d.diff, { drawFileList: true, matching: "lines", outputFormat: side ? "side-by-side" : "line-by-line", colorScheme: "dark" }) : ""),
    [d?.diff, side],
  );
  if (error) return <p className="settings-note err">{error}</p>;
  if (!d) return <p className="muted reviews-body">…</p>;
  const p = d.push;
  const open = p.status === "held" || p.status === "reviewing";
  return (
    <div className="reviews-body push-view">
      <div className="push-head">
        <button onClick={close}>← {t("All reviews")}</button>
        <h3>
          {t("Push #{id}", { id: p.id })} · {p.remote} <code>{p.branch}</code>
        </h3>
        <span className={"push-state st-" + p.status}>{t(p.status)}</span>
        {p.decided_by && <span className="muted">{t("by {who}", { who: p.decided_by })}</span>}
        {open && (
          <span className="push-actions">
            <button className="act-start" onClick={() => setDeciding(true)}>{t("Allow…")}</button>
            <button className="act-stop" onClick={() => setDeciding(false)}>{t("Refuse…")}</button>
          </span>
        )}
      </div>
      {p.error && <p className="settings-note warn">{p.error}</p>}
      <div className="push-grid">
        <div>
          <h4>{t("Commits")}</h4>
          <ul className="push-commits">
            {(p.commits ?? []).map((c) => (
              <li key={c.sha}>
                <code>{c.sha.slice(0, 10)}</code> {c.subject} <span className="muted">· {c.author} · {t("{n} files", { n: c.files })}</span>
              </li>
            ))}
          </ul>
        </div>
        <div>
          <h4>{t("Comments")}</h4>
          {(p.comments ?? []).length === 0 ? (
            <p className="muted">{p.status === "reviewing" ? t("The trusted model is still reading.") : t("The trusted model has no concerns.")}</p>
          ) : (
            <ul className="push-comments">
              {p.comments.map((c, i) => (
                <li key={i} className={"sev-" + (c.severity || "human")}>
                  <b>{c.by === "model" ? t("trusted model") : c.by}</b>
                  {c.severity && <span className="sev-tag">{t(c.severity)}</span>}
                  {c.file && (
                    <code>
                      {c.file}
                      {c.line ? ":" + c.line : ""}
                    </code>
                  )}
                  <div>{c.text}</div>
                </li>
              ))}
            </ul>
          )}
          <p className="muted small">{t("The model's comments are advice. They are not sent to the agent; what you write when you decide is.")}</p>
        </div>
      </div>
      <div className="push-diff-head">
        <h4>{t("Changes")}</h4>
        <label>
          <input type="checkbox" checked={side} onChange={(e) => setSide(e.target.checked)} /> {t("side by side")}
        </label>
      </div>
      <div className="push-diff" dangerouslySetInnerHTML={{ __html: rendered }} />
      {deciding !== null && (
        <Decide
          title={deciding ? t("Allow push #{id}", { id: p.id }) : t("Refuse push #{id}", { id: p.id })}
          note={deciding ? t("It goes upstream at once, with a token of the keystore.") : t("It does not go out. The agent is told, with your comment.")}
          withComment
          allow={deciding}
          open={free}
          send={(allow, comment, user, password) => post(API + "/decide", { id: p.id, allow, comment, user, password })}
          done={() => { setDeciding(null); load(); }}
          cancel={() => setDeciding(null)}
        />
      )}
    </div>
  );
}

function post(url, body) {
  return fetch(url, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }).then(async (r) => {
    const j = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(j.error || "HTTP " + r.status);
    return j;
  });
}

// Decide asks for the comment and the login, and sends the verdict.
function Decide({ title, note, withComment, allow, open, send, done, cancel }) {
  const [user, setUser] = useState(() => {
    try {
      return localStorage.getItem(WHO) || "";
    } catch {
      return "";
    }
  });
  const [password, setPassword] = useState("");
  const [comment, setComment] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState(null);
  const go = (verdict) => {
    setBusy(true);
    setError(null);
    try {
      localStorage.setItem(WHO, user);
    } catch {
      /* no storage */
    }
    send(verdict, comment, user, password)
      .then(done)
      .catch((e) => setError(e.message))
      .finally(() => setBusy(false));
  };
  return (
    <div className="veil" onClick={cancel || done}>
      <form className="confirm review-confirm" onClick={(e) => e.stopPropagation()} onSubmit={(e) => { e.preventDefault(); if (allow !== undefined) go(allow); }}>
        <h2>{title}</h2>
        <p>{note}</p>
        {withComment && (
          <label>
            {t("Comment for the agent")}
            <textarea rows={5} value={comment} onChange={(e) => setComment(e.target.value)} placeholder={t("What should it change? It reads this in its room.")} />
          </label>
        )}
        {!open && <><label>
          {t("Your Matrix name")}
          <input value={user} onChange={(e) => setUser(e.target.value)} autoComplete="username" autoFocus={!user} />
        </label>
        <label>
          {t("Your password")}
          <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="current-password" autoFocus={!!user} />
        </label></>}
        {error && <p className="err">{t(error)}</p>}
        <div className="confirm-row">
          <button type="button" onClick={cancel || done}>{t("cancel")}</button>
          {allow === undefined ? (
            <>
              <button type="button" className="act-stop" disabled={busy || (!open && (!user || !password))} onClick={() => go(false)}>{t("Refuse")}</button>
              <button type="button" className="act-start" disabled={busy || (!open && (!user || !password))} onClick={() => go(true)}>{t("Allow")}</button>
            </>
          ) : (
            <button type="submit" className={allow ? "act-start" : "act-stop"} disabled={busy || (!open && (!user || !password))}>
              {busy ? "…" : allow ? t("Allow") : t("Refuse")}
            </button>
          )}
        </div>
      </form>
    </div>
  );
}
