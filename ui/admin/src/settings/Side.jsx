import { useEffect, useRef } from "react";
import { t } from "../i18n.js";
import { mdNodes } from "../show/md.js";
import { children, find, missing, models, name, plain, rule, users } from "./lines.js";

// How an item of a list is called: by its name, its address, or its number.
const called = (es, e) => {
  if (!e.seq) return String(e.key);
  const n = find(es, [...e.path, "name"]) ?? find(es, [...e.path, "url"]);
  return plain(n?.value ?? "") || plain(e.value) || "#" + (e.key + 1);
};
const within = (path, part) => part.every((p, i) => path[i] === p);

// The sections of the file and what is in them; a third layer only where the
// cursor is, so the list stays short enough to read.
export function Outline({ look, schema, bad, go, add }) {
  const { es, here } = look;
  const on = useRef(null);
  useEffect(() => {
    on.current?.scrollIntoView({ block: "nearest" });
  }, [name(here.path)]);
  const shown = es.filter((e) => e.path.length <= 2 || (e.path.length <= 4 && within(here.path, e.path.slice(0, 2)) && (e.path.length === 3 || within(here.path, e.path.slice(0, 3)))));
  const current = [...shown].reverse().find((e) => within(here.path, e.path));
  return (
    <nav className="outline" aria-label={t("Outline")}>
      <ul>
        {shown.map((e) => {
          const wrong = bad.some((l) => l >= e.line && l <= e.end);
          const short = !e.seq && e.value && !e.text && e.path.length > 1 ? plain(e.value) : "";
          return (
            <li key={name(e.path)} style={{ "--d": e.path.length - 1 }}>
              <button ref={e === current ? on : null} className={(e === current ? "on " : "") + (e.path.length === 1 ? "top " : "") + (wrong ? "wrong" : "")} onClick={() => go(e.path)}>
                {called(es, e)}
                {short && <span>{short}</span>}
              </button>
            </li>
          );
        })}
        {missing(schema, es, []).map((m) => (
          <li key={"+" + m.key}>
            <button className="absent" onClick={() => add([], m.key)} title={m.rule?.description}>
              + {m.key}
            </button>
          </li>
        ))}
      </ul>
    </nav>
  );
}

function Words({ md }) {
  const box = useRef(null);
  useEffect(() => {
    box.current?.replaceChildren(...mdNodes(md));
  }, [md]);
  return <div className="msg-text md" ref={box} />;
}

const typeOf = (r) => {
  const ty = Array.isArray(r.type) ? r.type.join(" / ") : r.type;
  if (r.enum) return null;
  if (ty === "array") return t("a list");
  if (ty === "boolean") return t("true or false");
  if (ty === "integer") return t("a whole number");
  if (ty === "number") return t("a number");
  return (r.maxLength ?? 0) > 1000 ? t("a text over several lines") : null;
};

const bounds = (r) => {
  const lo = r.minimum ?? r.exclusiveMinimum;
  const hi = r.maximum;
  if (lo === undefined && hi === undefined) return r.maxLength ? t("at most {n} characters", { n: r.maxLength }) : null;
  if (hi === undefined) return t("{lo} or more", { lo });
  if (lo === undefined) return t("up to {hi}", { hi });
  return r.exclusiveMinimum !== undefined ? t("above {lo}, up to {hi}", { lo, hi }) : t("{lo} to {hi}", { lo, hi });
};

// What the file says elsewhere that matters here: a model and who uses it, and
// the value an agent takes over because it has none of its own.
function Around({ look, go }) {
  const { es, here } = look;
  const { path } = here;
  const link = (p, text) => (
    <button key={name(p)} className="way" onClick={() => go(p)}>
      {text ?? name(p)}
    </button>
  );
  const section = path[0] === "agents" ? path.slice(0, 2) : path[0] === "trusted" ? path.slice(0, 1) : null;
  const uses = section && plain(find(es, [...section, "inference"])?.value ?? "");
  if (path[0] === "inference" && path.length >= 2) {
    const who = users(es, path[1]);
    return (
      <p>
        {t("Used by:")} {who.length ? who.map((p) => link(p, name(p.slice(0, -1)))) : t("nobody")}
      </p>
    );
  }
  if (section && path.at(-1) === "inference") {
    if (!uses) return <p>{t("Models in this file:")} {models(es).map((m) => link(["inference", m], m))}</p>;
    const m = ["inference", uses];
    if (!find(es, m)) return <p className="bad">{t("There is no model {name} under inference.", { name: uses })}</p>;
    return (
      <>
        <p>{t("This model:")} {link(m, uses)}</p>
        <table className="values">
          <tbody>
            {children(es, m).map((e) => (
              <tr key={e.key}><td>{e.key}</td><td>{plain(e.value)}</td></tr>
            ))}
          </tbody>
        </table>
      </>
    );
  }
  if (section && path[section.length] === "model") {
    const all = uses ? children(es, ["inference", uses]).filter((e) => e.key !== "base_url" && e.key !== "model") : [];
    const one = path.length > section.length + 1 && all.find((e) => e.key === path.at(-1));
    if (one) return <p>{t("Without a value here it is {value}, from", { value: plain(one.value) })} {link(one.path)}</p>;
    if (path.length > section.length + 1 || !all.length) return null;
    return (
      <>
        <p>{t("Taken over from")} {link(["inference", uses])}{t(", unless it stands here:")}</p>
        <table className="values">
          <tbody>
            {all.map((e) => {
              const own = find(es, [...path, e.key]);
              return <tr key={e.key} className={own ? "over" : ""}><td>{e.key}</td><td>{plain(e.value)}{own && " → " + plain(own.value)}</td></tr>;
            })}
          </tbody>
        </table>
      </>
    );
  }
  return null;
}

// The documentation of the setting the cursor is on.
export function Help({ look, schema, go, add }) {
  const { es, here } = look;
  const { path } = here;
  // A plain item of a list has no words of its own: its list has.
  const at = typeof path.at(-1) === "number" && !rule(schema, path)?.description ? path.slice(0, -1) : path;
  const r = rule(schema, at);
  const open = rule(schema, path);
  const more = open?.properties ? missing(schema, es, path) : [];
  const links = r?.["x-links"] ?? [];
  const facts = r
    ? [
        [t("Value"), at.length ? typeOf(r) : null],
        [t("Allowed"), r.enum?.join(", ")],
        [t("Range"), bounds(r)],
        [t("Default"), r.default === undefined ? null : String(r.default)],
        [t("Example"), r.examples?.map(String).join(", ")],
      ].filter(([, v]) => v)
    : [];
  return (
    <section className="help" aria-live="polite">
      <div className="crumbs">
        <button onClick={() => go([])}>torhaus.yaml</button>
        {path.map((p, i) => {
          const part = path.slice(0, i + 1);
          const e = find(es, part);
          return <button key={i} onClick={() => go(part)}>{e ? called(es, e) : String(p)}</button>;
        })}
      </div>
      {r ? (
        <>
          <Words md={r.description ?? ""} />
          {at.length === 0 && (
            <p>{t("Models stand under inference. An agent names one of them, and what it writes under model is its own.")}</p>
          )}
          {facts.length > 0 && (
            <dl>
              {facts.map(([k, v]) => (
                <div key={k}><dt>{k}</dt><dd>{v}</dd></div>
              ))}
            </dl>
          )}
          <Around look={look} go={go} />
          {links.length > 0 && (
            <ul className="help-links">
              {links.map(([text, to]) => (
                <li key={to}><a href={to} target="_blank" rel="noopener noreferrer">{t(text)} ↗</a></li>
              ))}
            </ul>
          )}
          {more.length > 0 && (
            <>
              <h4>{at.length ? t("Not set here yet") : t("Sections not in the file")}</h4>
              <div className="more">
                {more.map((m) => (
                  <button key={m.key} title={m.rule?.description} onClick={() => add(path, m.key)}>+ {m.key}</button>
                ))}
              </div>
            </>
          )}
        </>
      ) : (
        <p className="muted">{path.includes("extra") ? t("This goes to the harness as it is. Torhaus does not know it.") : t("This is not a setting the installation knows.")}</p>
      )}
    </section>
  );
}
