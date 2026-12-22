import { useEffect, useRef, useState } from "react";
import { t, locale } from "../i18n.js";
import { createEditor } from "./editor.js";

const API = "/admin/api/config";
const WHO = "torhaus.admin.who";

// The advanced view: the installation's settings as one YAML file. The editor
// helps (problems, hover help and completion from the schema); the admin
// service decides, and saving always asks who is saving.
export default function Settings({ close }) {
  const box = useRef(null);
  const ed = useRef(null);
  const server = useRef([]);
  const [info, setInfo] = useState(null);
  const [error, setError] = useState(null);
  const [problems, setProblems] = useState(null); // the server's, at the last check
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);
  const [result, setResult] = useState(null);
  const [shown, setShown] = useState(null); // an old version loaded into the editor

  const load = () =>
    fetch(API, { cache: "no-store" })
      .then((r) => (r.ok ? r.json() : Promise.reject(new Error("HTTP " + r.status))))
      .then(setInfo)
      .catch((e) => setError(e.message));
  useEffect(() => {
    load();
  }, []);

  useEffect(() => {
    if (!info || !box.current || ed.current) return;
    ed.current = createEditor(box.current, {
      text: info.text,
      schema: info.schema,
      onChange: () => {
        setDirty(true);
        server.current = [];
        setProblems(null);
      },
      serverProblems: () => server.current,
    });
    server.current = info.problems ?? [];
    return () => {
      ed.current?.destroy();
      ed.current = null;
    };
  }, [info]);

  const check = () =>
    fetch(API + "/check", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ text: ed.current.text() }) })
      .then((r) => r.json())
      .then((j) => {
        server.current = j.problems ?? [];
        setProblems(server.current);
        ed.current.relint();
        return server.current;
      });

  const loadVersion = (name) =>
    fetch(API + "/version?name=" + encodeURIComponent(name), { cache: "no-store" })
      .then((r) => r.json())
      .then((j) => {
        if (j.text == null) return;
        ed.current.set(j.text);
        setShown(name);
      });

  const drift = info?.drift ?? [];
  return (
    <div className="settings">
      <div className="settings-head">
        <h2>{t("Settings")}</h2>
        <code className="muted">torhaus.yaml</code>
        <span className="settings-state">
          {problems == null ? (
            <span className="muted">{dirty ? t("changed, not saved") : t("saved")}</span>
          ) : problems.length === 0 ? (
            <span className="ok">{t("the admin service finds no problems")}</span>
          ) : (
            <span className="bad">{t("{n} problems", { n: problems.length })}</span>
          )}
        </span>
        <button onClick={check} disabled={!info}>
          {t("Check")}
        </button>
        <button className="act-start" onClick={() => check().then((p) => p.length === 0 && setSaving(true))} disabled={!info}>
          {t("Save…")}
        </button>
        <button onClick={close}>{t("close")}</button>
      </div>
      {error && <p className="err settings-note">{error}</p>}
      {info?.new && <p className="settings-note">{t("This installation has no torhaus.yaml yet. This one is made from config.env; saving writes it.")}</p>}
      {drift.length > 0 && (
        <p className="settings-note warn">
          {t("Changed outside this page since the last save: {list}. Saving writes the values shown here.", { list: drift.join(", ") })}
        </p>
      )}
      {shown && <p className="settings-note">{t("Showing the earlier version {name}. Save it to go back to it.", { name: shown })}</p>}
      <div className="settings-body">
        <div className="settings-editor" ref={box} />
        <aside className="settings-side">
          <h3>{t("How a change takes effect")}</h3>
          <p>
            <b>{t("apply")}</b> — {t("the parts that read it restart (temperature, thinking, limits).")}
          </p>
          <p>
            <b>{t("reinstall")}</b> — {t("when that part is installed again (model address, VM size, research sites, admin buttons).")}
          </p>
          <p>
            <b>hermes</b> — {t("written into Hermes' own config when the agents start. The fence is written over it.")}
          </p>
          <p className="muted">{t("Hover a setting for what it does. Ctrl+Space lists what can stand where the cursor is.")}</p>
          <h3>{t("Earlier versions")}</h3>
          {(info?.versions ?? []).length === 0 && <p className="muted">{t("none yet")}</p>}
          <ul className="versions">
            {(info?.versions ?? []).map((v) => (
              <li key={v.name}>
                <button className={shown === v.name ? "on" : ""} onClick={() => loadVersion(v.name)}>
                  {new Date(v.at).toLocaleString(locale())}
                </button>
              </li>
            ))}
          </ul>
        </aside>
      </div>
      {saving && (
        <Save
          text={ed.current.text()}
          canApply={info?.can_apply}
          close={() => setSaving(false)}
          done={(j) => {
            setResult(j);
            setDirty(false);
            setShown(null);
            setSaving(false);
            fetch(API, { cache: "no-store" })
              .then((r) => r.json())
              .then((n) => setInfo((o) => ({ ...n, text: o.text, schema: o.schema })));
          }}
          failed={(ps) => {
            server.current = ps;
            setProblems(ps);
            ed.current.relint();
          }}
        />
      )}
      {result && <Saved result={result} close={() => setResult(null)} />}
    </div>
  );
}

function Save({ text, canApply, close, done, failed }) {
  const [user, setUser] = useState(() => {
    try {
      return localStorage.getItem(WHO) ?? "";
    } catch {
      return "";
    }
  });
  const [password, setPassword] = useState("");
  const [apply, setApply] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState(null);
  const submit = (e) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    fetch(API + "/save", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ text, user, password, apply }) })
      .then((r) => r.json().then((j) => ({ ok: r.ok, j })))
      .then(({ ok, j }) => {
        if (!ok) {
          if (j.problems) failed(j.problems);
          throw new Error(j.error ?? "refused");
        }
        done(j);
      })
      .catch((err) => setError(err.message))
      .finally(() => setBusy(false));
  };
  return (
    <div className="veil" onClick={close}>
      <form className="confirm" onClick={(e) => e.stopPropagation()} onSubmit={submit}>
        <h2>{t("Save the settings?")}</h2>
        <p>{t("The file is checked again, the previous version is kept, and config.env and Hermes' settings are written from it.")}</p>
        <label>
          {t("Your Matrix name")}
          <input value={user} onChange={(e) => setUser(e.target.value)} autoComplete="username" autoFocus={!user} />
        </label>
        <label>
          {t("Your password")}
          <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="current-password" autoFocus={!!user} />
        </label>
        {canApply && (
          <label className="check">
            <input type="checkbox" checked={apply} onChange={(e) => setApply(e.target.checked)} />
            {t("Apply now: the agents, their gateway and the firewall restart. A task in progress stops.")}
          </label>
        )}
        {error && <p className="err">{error}</p>}
        <div className="confirm-row">
          <button type="button" onClick={close}>
            {t("cancel")}
          </button>
          <button type="submit" className="act-start" disabled={busy || !user || !password}>
            {busy ? "…" : t("Save")}
          </button>
        </div>
      </form>
    </div>
  );
}

function Saved({ result, close }) {
  const n = result.next ?? {};
  return (
    <div className="veil" onClick={close}>
      <div className="confirm" onClick={(e) => e.stopPropagation()}>
        <h2>{t("Saved")}</h2>
        {(n.apply ?? []).length > 0 && (
          <p>
            {result.applied != null ? t("Applied:") : t("Takes effect with “apply”:")} <code>{n.apply.join(", ")}</code>
          </p>
        )}
        {n.hermes && <p>{result.applied != null ? t("The agents restarted with the new Hermes settings.") : t("Hermes' settings take effect when the agents restart.")}</p>}
        {(n.reinstall ?? []).length > 0 && (
          <p>
            {t("Takes effect when the part is installed again:")} <code>{n.reinstall.join(", ")}</code>
          </p>
        )}
        {(n.apply ?? []).length === 0 && !n.hermes && (n.reinstall ?? []).length === 0 && <p>{t("Nothing that is applied changed.")}</p>}
        {result.apply_error && <p className="err">{result.apply_error}</p>}
        {result.applied && <pre className="applied">{result.applied}</pre>}
        <div className="confirm-row">
          <button onClick={close} autoFocus>
            {t("OK")}
          </button>
        </div>
      </div>
    </div>
  );
}
