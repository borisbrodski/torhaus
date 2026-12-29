// What each line of torhaus.yaml is about. Folding, the outline, the help on
// the right and completion all ask this. It reads the file line by line and
// not as a whole, because it has to answer while a line is half written.
//
// An entry: { path, key, line, indent, value, end, text, seq }
//   path   ["git", "remotes", 0, "url"]
//   line   where it begins (from 0), end: its last line with something in it
//   value  what stands behind the colon
//   text   true for a text over several lines (| or >)
//   seq    true for an item of a list

const KEY = /^("[^"]*"|'[^']*'|[^\s#:\-[\]{},"'][^:#]*?|-[^\s:][^:#]*?)\s*:(?:\s+(.*))?$/;
const bare = (s) => s.replace(/^(["'])(.*)\1$/, "$2");
const noComment = (s) => {
  let quote = "";
  for (let i = 0; i < s.length; i++) {
    const c = s[i];
    if (quote) {
      if (c === quote) quote = "";
    } else if (c === '"' || c === "'") quote = c;
    else if (c === "#" && (i === 0 || /\s/.test(s[i - 1]))) return s.slice(0, i).trimEnd();
  }
  return s.trimEnd();
};
const depthOf = (s) => {
  let d = 0;
  let quote = "";
  for (const c of s) {
    if (quote) {
      if (c === quote) quote = "";
    } else if (c === '"' || c === "'") quote = c;
    else if (c === "[" || c === "{") d++;
    else if (c === "]" || c === "}") d--;
  }
  return d;
};

export function entries(text) {
  const out = [];
  const stack = [];
  const lines = text.split("\n");
  let block = null; // the text we are in
  let flow = 0; // open brackets
  const reach = (i) => stack.forEach((e) => (e.end = i));
  const add = (e) => {
    out.push(e);
    stack.push(e);
  };
  const parent = () => stack[stack.length - 1];
  lines.forEach((raw, i) => {
    const indent = raw.length - raw.trimStart().length;
    if (block) {
      if (!raw.trim()) return;
      if (indent > block.indent) return reach(i);
      block = null;
    }
    if (flow > 0) {
      flow += depthOf(noComment(raw));
      return reach(i);
    }
    let rest = noComment(raw.trimStart());
    if (!rest || rest === "---") return;
    let col = indent;
    while (rest === "-" || rest.startsWith("- ")) {
      while (parent() && (parent().indent > col || (parent().indent === col && parent().seq))) stack.pop();
      const p = parent();
      const n = p ? (p.items = (p.items ?? 0) + 1) - 1 : 0;
      add({ path: [...(p?.path ?? []), n], key: n, line: i, indent: col, value: "", end: i, text: false, seq: true });
      const after = rest.slice(1);
      const gap = after.length - after.trimStart().length;
      col += 1 + gap;
      rest = after.trimStart();
    }
    const m = KEY.exec(rest);
    if (m) {
      while (parent() && parent().indent >= col) stack.pop();
      const value = m[2] ?? "";
      const key = bare(m[1]);
      const e = { path: [...(parent()?.path ?? []), key], key, line: i, indent: col, value, end: i, text: /^[|>][+-]?\d*[+-]?$/.test(value), seq: false };
      add(e);
      if (e.text) block = e;
      else flow = Math.max(0, depthOf(value));
    } else if (rest && parent()?.line === i) {
      parent().value = rest;
      flow = Math.max(0, depthOf(rest));
    }
    reach(i);
  });
  return out;
}

export const name = (path) => path.join(".");

export const find = (es, path) => es.find((e) => name(e.path) === name(path)) ?? null;

export const children = (es, path) => es.filter((e) => e.path.length === path.length + 1 && path.every((p, i) => e.path[i] === p));

// The setting a place in the file belongs to. On an empty line it is the
// section that something written there would go into: `into` is true then.
export function at(es, text, line, ch) {
  const raw = text.split("\n")[line] ?? "";
  const here = es.filter((e) => e.line === line && (e.indent <= ch || e.indent === raw.length - raw.trimStart().length));
  if (here.length) return { path: here[here.length - 1].path, into: false };
  const inside = es.filter((e) => e.line < line && line <= e.end);
  const deepest = inside[inside.length - 1];
  if (deepest && (deepest.text || /^[[{]/.test(deepest.value))) return { path: deepest.path, into: false };
  const col = raw.trim() && !raw.trim().startsWith("#") ? raw.length - raw.trimStart().length : Math.min(ch, raw.length);
  let limit = col;
  for (let i = es.length - 1; i >= 0; i--) {
    const e = es[i];
    if (e.line >= line) continue;
    if (e.indent < limit && !e.text) return { path: e.path, into: true };
    limit = Math.min(limit, e.indent + 1);
  }
  return { path: [], into: true };
}

// ---- the schema's words about a setting ----------------------------------------

const deref = (schema, n) => {
  for (let i = 0; n?.$ref && i < 10; i++) {
    const { $ref, ...own } = n;
    n = { ...$ref.slice(2).split("/").reduce((o, k) => o?.[k], schema), ...own };
  }
  return n;
};

// Two kinds of value in one setting ("oneOf") are shown as one list of words.
const flat = (n) => {
  if (!n?.oneOf) return n;
  const all = n.oneOf.flatMap((o) => o.enum ?? (o.type === "boolean" ? [true, false] : []));
  return all.length ? { ...n, enum: all } : n;
};

export function rule(schema, path) {
  let n = deref(schema, schema);
  for (const p of path) {
    if (typeof p === "number") n = n?.items;
    else n = n?.properties?.[p] ?? (typeof n?.additionalProperties === "object" ? n.additionalProperties : undefined);
    n = deref(schema, n);
    if (!n) return null;
  }
  return flat(n);
}

// What could still be written into a section, in the schema's order.
export function missing(schema, es, path) {
  const n = rule(schema, path);
  const there = new Set(children(es, path).map((e) => e.key));
  return Object.keys(n?.properties ?? {})
    .filter((k) => !there.has(k))
    .map((k) => ({ key: k, rule: rule(schema, [...path, k]), required: (n.required ?? []).includes(k) }));
}

// The names of the models, and who uses which.
export const models = (es) => children(es, ["inference"]).map((e) => e.key);
export const users = (es, model) =>
  es.filter((e) => e.key === "inference" && e.path.length > 1 && bare(e.value) === model).map((e) => e.path);
export const plain = bare;
