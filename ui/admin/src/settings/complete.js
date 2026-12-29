// What can stand where the cursor is. Names come from the file itself (the
// models under inference), from the schema (settings, allowed words) and from
// the installation (secrets in the password store, models an endpoint serves,
// branches of a repository).
import { entries, at, find, rule, missing, models, plain } from "./lines.js";

const quoted = (v) => (/^(on|off|yes|no|true|false|null|~|)$/i.test(v) || /[:#[\]{},&*!|>'"%@`]/.test(v) ? JSON.stringify(v) : v);
const kind = (r) => (Array.isArray(r?.type) ? r.type[0] : r?.type);
const words = (r) => (r?.description ?? "").split(/(?<=[.:]) /)[0];

// The values a setting can have: [{ label, detail }].
export function values(schema, es, path, known) {
  const r = rule(schema, path) ?? (typeof path.at(-1) === "number" ? rule(schema, path.slice(0, -1))?.items : null);
  if (!r) return [];
  const list = typeof path.at(-1) === "number" ? rule(schema, path.slice(0, -1)) : r;
  const from = r["x-from"] ?? list?.["x-from"];
  if (from === "inference")
    return models(es).map((m) => ({ label: m, detail: plain(find(es, ["inference", m, "model"])?.value ?? "") }));
  if (from === "secrets") return (known?.secrets ?? []).map((s) => ({ label: s, detail: "in the password store" }));
  if (from === "models") {
    const url = plain(find(es, [...path.slice(0, -1), "base_url"])?.value ?? "");
    return (known?.models?.[url] ?? []).map((m) => ({ label: m, detail: "served there" }));
  }
  if (from === "branches") {
    const i = path.findIndex((p) => typeof p === "number");
    const repo = plain(find(es, [...path.slice(0, i + 1), "name"])?.value ?? "");
    return (known?.branches?.[repo] ?? []).map((b) => ({ label: b, detail: "branch of " + repo }));
  }
  if (r.enum) return r.enum.map((v) => ({ label: String(v), detail: v === r.default ? "default" : "", raw: typeof v !== "string" }));
  if (kind(r) === "boolean") return [true, false].map((v) => ({ label: String(v), detail: v === r.default ? "default" : "", raw: true }));
  const out = [];
  if (r.default !== undefined) out.push({ label: String(r.default), detail: "default", raw: typeof r.default !== "string" });
  for (const x of r.examples ?? []) if (x !== r.default) out.push({ label: String(x), detail: "example", raw: typeof x !== "string" });
  return out;
}

// The text that writes a setting's name, with its place for the value.
export function opening(key, r, indent) {
  const deeper = "\n" + " ".repeat(indent + 2);
  const t = kind(r);
  if (t === "object") return key + ":" + deeper;
  if (t === "array") return kind(r.items) === "object" ? key + ":" + deeper + "- " : key + ": []";
  if (t === "string" && (r.maxLength ?? 0) > 1000) return key + ": |" + deeper;
  return key + ": ";
}

const NEW_MODEL = (indent) => ["base_url: http://127.0.0.1:8000/v1", "model: "].join("\n" + " ".repeat(indent + 2));

// complete answers { from, to, options } for a position (line and ch from 0),
// from and to on the same line; null when there is nothing to offer.
export function complete(schema, text, line, ch, known) {
  const raw = text.split("\n")[line] ?? "";
  const es = entries(text);
  const before = raw.slice(0, ch);
  const own = es.filter((e) => e.line === line && !e.seq).at(-1);
  const item = es.filter((e) => e.line === line && e.seq).at(-1);

  // Behind a colon: the whole value is replaced.
  const colon = own ? raw.indexOf(":", own.indent + String(own.key).length) : -1;
  if (own && ch > colon) {
    if (own.text) return null;
    if (/^\[/.test(own.value)) return inList(schema, es, own.path, raw, ch, known);
    const start = colon + 1 + (raw.slice(colon + 1).length - raw.slice(colon + 1).trimStart().length);
    const from = Math.min(Math.max(start, colon + 1), Math.max(ch, colon + 1));
    const options = values(schema, es, own.path, known).map((v) => ({ ...v, apply: (raw[colon + 1] === " " ? "" : " ") + (v.raw ? v.label : quoted(v.label)), type: "constant" }));
    return options.length ? { from: raw[colon + 1] === " " ? from : colon + 1, to: raw[colon + 1] === " " ? Math.max(from, start + own.value.length) : ch, options } : null;
  }
  // In a list with dashes.
  if (item && !own && kind(rule(schema, item.path)) !== "object") {
    const from = Math.min(ch, item.indent + 2);
    const options = values(schema, es, item.path, known).map((v) => ({ ...v, apply: v.raw ? v.label : quoted(v.label), type: "constant" }));
    return options.length ? { from, to: from + item.value.length, options } : null;
  }

  // The name of a setting.
  const word = /[\w.-]*$/.exec(before)[0];
  const from = ch - word.length;
  if (before.slice(0, from).replace(/^\s*(- +)*/, "") !== "") return null;
  const place = own ? { path: own.path.slice(0, -1) } : item && ch > item.indent ? { path: item.path } : at(es, text, line, ch);
  if (!own && !place.into && !item) return null; // inside a text
  const to = own ? own.indent + String(own.key).length : from + /^[\w.-]*/.exec(raw.slice(from))[0].length;
  const options = missing(schema, es, place.path)
    .filter((m) => m.rule)
    .map((m) => ({
      label: m.key,
      detail: m.required ? "needed" : "",
      info: words(m.rule),
      apply: own ? m.key : opening(m.key, m.rule, from),
      type: "property",
      boost: m.required ? 1 : 0,
    }));
  const r = rule(schema, place.path);
  if (!own && place.path.length === 1 && place.path[0] === "inference")
    options.push({ label: "new model", detail: "name, address and model", info: r?.description, apply: "my-model:\n" + " ".repeat(from + 2) + NEW_MODEL(from), type: "text" });
  if (!own && kind(r) === "array" && kind(r.items) === "object")
    options.push({ label: "- new entry", detail: "", info: r.description, apply: "- " + (rule(schema, [...place.path, 0]).required ?? []).map((k) => k + ": ").join("\n" + " ".repeat(from + 2)), type: "text" });
  return options.length ? { from, to, options } : null;
}

// Between [ and ]: one name of the list.
function inList(schema, es, path, raw, ch, known) {
  const start = Math.max(raw.lastIndexOf("[", ch - 1), raw.lastIndexOf(",", ch - 1)) + 1;
  const rest = /^[^,\]]*/.exec(raw.slice(ch))[0].length;
  if (start === 0 || raw.lastIndexOf("]", ch - 1) >= start) return null;
  const from = Math.min(ch, start + /^\s*/.exec(raw.slice(start))[0].length);
  const have = new Set(raw.slice(raw.indexOf("[") + 1, raw.lastIndexOf("]")).split(",").map((s) => plain(s.trim())));
  const mine = plain(raw.slice(from, ch + rest).trim());
  const options = values(schema, es, [...path, 0], known)
    .filter((v) => v.label === mine || !have.has(v.label))
    .map((v) => ({ ...v, apply: v.raw ? v.label : quoted(v.label), type: "constant" }));
  return options.length ? { from, to: ch + rest, options } : null;
}
