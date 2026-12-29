import { useEffect, useRef, useState } from "react";
import { t, locale } from "../i18n.js";
import { createEditor } from "./editor.js";
import { Help, Outline } from "./Side.jsx";

const API = "/admin/api/config";
const WHO = "torhaus.admin.who";
const VIEW = "torhaus.admin.settings.view"; // what was open, and how far down

const readView = () => {
  try {
    return JSON.parse(localStorage.getItem(VIEW)) ?? null;
  } catch {
    return null;
  }
};
const keepView = (v) => {
  try {
    localStorage.setItem(VIEW, JSON.stringify(v));
  } catch {
    /* no storage: the next visit starts as at first */
  }
};

// Changes that were not saved outlive a look at another view. They stay in
// this page's memory only.
let draft = null; // { base, text }

// The advanced view: the installation's settings as one YAML file. The editor
// helps (problems, hover help and completion from the schema); the admin
// service decides, and saving always asks who is saving.
export default function Settings({ close, at }) {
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

  const [look, setLook] = useState(null); // where the cursor is
  const [bad, setBad] = useState([]); // lines with a problem
  const [back, setBack] = useState(false); // unsaved changes were brought back
  const known = useRef(null);
  const clean = useRef(""); // the text without changes

  const load = () =>
    fetch(API, { cache: "no-store" })
      .then((r) => (r.ok ? r.json() : Promise.reject(new Error("HTTP " + r.status))))
      .then(setInfo)
      .catch((e) => setError(e.message));
  useEffect(() => {
    load();
    fetch(API + "/known", { cache: "no-store" })
      .then((r) => (r.ok ? r.json() : null))
      .then((k) => (known.current = k))
      .catch(() => {}); // completion then offers what the file and the schema know
  }, []);

  useEffect(() => {
    if (!info || !box.current || ed.current) return;
    const view = readView();
    const mine = draft && draft.base === info.text ? draft.text : null;
    draft = null;
    clean.current = info.text;
    ed.current = createEditor(box.current, {
      text: mine ?? info.text,
      schema: info.schema,
      remembered: view,
      known: () => known.current,
      onFold: (f) => keepView({ ...f, top: ed.current?.top() ?? view?.top ?? 0 }),
      onLook: setLook,
      onProblems: setBad,
      onChange: () => {
        setDirty(true);
        server.current = [];
        setProblems(null);
      },
      serverProblems: () => server.current,
    });
    if (mine != null) {
      setDirty(true);
      setBack(true);
    }
    server.current = info.problems ?? [];
    if (at) ed.current.go(at);
    else if (view?.top) ed.current.scrollTo(view.top);
    return () => {
      const e = ed.current;
      keepView({ ...e.folds(), top: e.top() });
      if (e.text() !== clean.current) draft = { base: clean.current, text: e.text() };
      e.destroy();
      ed.current = null;
    };
  }, [info !== null]);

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
        <span className="folds">
          <button onClick={() => ed.current.foldAsAtFirst()} disabled={!info} title={t("Close everything below the second layer")}>
            {t("Fold")}
          </button>
          <button onClick={() => ed.current.unfoldAll()} disabled={!info} title={t("Open every section and every text")}>
            {t("Unfold all")}
          </button>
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
      {info?.converted && <p className="settings-note">{t("Your file is shown in today's form: models under inference, one section per agent, the constitution in the file. Saving keeps the old one under earlier versions.")}</p>}
      {drift.length > 0 && (
        <p className="settings-note warn">
          {t("Changed outside this page since the last save: {list}. Saving writes the values shown here.", { list: drift.join(", ") })}
        </p>
      )}
      {back && dirty && (
        <p className="settings-note">
          {t("These are your changes from before; they are not saved.")}{" "}
          <button
            className="way"
            onClick={() => {
              ed.current.set(clean.current);
              setDirty(false);
              setBack(false);
            }}
          >
            {t("Discard them")}
          </button>
        </p>
      )}
      {shown && <p className="settings-note">{t("Showing the earlier version {name}. Save it to go back to it.", { name: shown })}</p>}
      <div className="settings-body">
        <div className="settings-editor" ref={box} />
        <aside className="settings-side">
          {look && info && (
            <>
              <Outline look={look} schema={info.schema} bad={bad} go={(p) => ed.current.visit(p)} add={(p, k) => ed.current.add(p, k)} />
              <Help look={look} schema={info.schema} go={(p) => ed.current.visit(p)} add={(p, k) => ed.current.add(p, k)} />
            </>
          )}
          <details>
            <summary>{t("How a change takes effect")}</summary>
            <p>{t("Save and apply: parts that are switched on appear, parts that are switched off disappear, and only what changed restarts. The constitution and the prompts count from the next message and the next task.")}</p>
            <p className="muted">{t("Ctrl+Space lists what can stand where the cursor is.")}</p>
          </details>
          <details>
            <summary>{t("Earlier versions")}</summary>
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
          </details>
        </aside>
      </div>
      {saving && (
        <Save
          text={ed.current.text()}
          canApply={info?.can_apply}
          open={info?.open}
          close={() => setSaving(false)}
          done={(j) => {
            setResult(j);
            clean.current = ed.current.text();
            setDirty(false);
            setBack(false);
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

function Save({ text, canApply, open, close, done, failed }) {
  const [user, setUser] = useState(() => {
    try {
      return localStorage.getItem(WHO) ?? "";
    } catch {
      return "";
    }
  });
  const [password, setPassword] = useState("");
  const [apply, setApply] = useState(true);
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
        <p>{t("The file is checked again, and the previous version is kept.")}</p>
        {!open && <><label>
          {t("Your Matrix name")}
          <input value={user} onChange={(e) => setUser(e.target.value)} autoComplete="username" autoFocus={!user} />
        </label>
        <label>
          {t("Your password")}
          <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="current-password" autoFocus={!!user} />
        </label></>}
        {canApply && (
          <label className="check">
            <input type="checkbox" checked={apply} onChange={(e) => setApply(e.target.checked)} />
            {t("Apply now. What changed restarts; if that is an agent, its task in progress stops.")}
          </label>
        )}
        {error && <p className="err">{error}</p>}
        <div className="confirm-row">
          <button type="button" onClick={close}>
            {t("cancel")}
          </button>
          <button type="submit" className="act-start" autoFocus={open} disabled={busy || (!open && (!user || !password))}>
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
        {(n.apply ?? []).length > 0 ? (
          <p>
            {result.applied != null ? t("Applied:") : t("Takes effect with “apply”:")} <code>{n.apply.join(", ")}</code>
          </p>
        ) : (
          <p>{t("Nothing that is applied changed.")}</p>
        )}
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
