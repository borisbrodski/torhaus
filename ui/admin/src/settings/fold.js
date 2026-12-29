// What is closed in the settings file. At first: the second layer, so the page
// shows every section and what is in it, and no long text. After that: what
// the human left open or closed, remembered by name and not by line.
import { foldEffect, unfoldEffect, foldedRanges, ensureSyntaxTree } from "@codemirror/language";
import { entries, name } from "./lines.js";

const LONG_TEXT = 3;

// The lines behind a setting's first one, for every setting that has some.
export function ranges(state) {
  const doc = state.doc;
  return entries(doc.toString())
    .filter((e) => e.end > e.line)
    .map((e) => ({ id: name(e.path), from: doc.line(e.line + 1).to, to: doc.line(e.end + 1).to, depth: e.path.length, text: e.text, lines: e.end - e.line }));
}

export const closedAtFirst = (r) => r.depth === 2 || (r.text && r.lines >= LONG_TEXT);

// view: { closed: [names], known: [names] } as remember() made it, or null.
export function closedNow(state, view) {
  const known = new Set(view?.known ?? []);
  const closed = new Set(view?.closed ?? []);
  return ranges(state).filter((r) => (known.has(r.id) ? closed.has(r.id) : closedAtFirst(r)));
}

function open(view) {
  const out = [];
  foldedRanges(view.state).between(0, view.state.doc.length, (from, to) => {
    out.push(unfoldEffect.of({ from, to }));
  });
  return out;
}

export function show(view, remembered) {
  const effects = [...open(view), ...closedNow(view.state, remembered).map(({ from, to }) => foldEffect.of({ from, to }))];
  if (effects.length) view.dispatch({ effects });
}

export function openAll(view) {
  const effects = open(view);
  if (effects.length) view.dispatch({ effects });
}

// Two settings can begin on one line ("- name: x"); a closed line closes both.
export function remember(state) {
  const all = ranges(state);
  const lines = new Set();
  foldedRanges(state).between(0, state.doc.length, (from) => {
    lines.add(state.doc.lineAt(from).number);
  });
  return { known: all.map((r) => r.id), closed: all.filter((r) => lines.has(state.doc.lineAt(r.from).number)).map((r) => r.id) };
}

// Opens whatever hides one of these positions.
export function openAt(view, positions) {
  const effects = [];
  foldedRanges(view.state).between(0, view.state.doc.length, (from, to) => {
    if (positions.some((p) => p > from && p <= to)) effects.push(unfoldEffect.of({ from, to }));
  });
  if (effects.length) view.dispatch({ effects });
}

// Where a setting stands: the pair of a dotted path, or null.
function pairOf(state, path) {
  const tree = ensureSyntaxTree(state, state.doc.length, 1000);
  let map = tree?.topNode.getChild("Document")?.getChild("BlockMapping");
  let pair = null;
  for (const key of path) {
    pair = map?.getChildren("Pair").find((p) => {
      const k = p.getChild("Key");
      return k && state.sliceDoc(k.from, k.to).trim() === key;
    });
    if (!pair) return null;
    map = pair.getChild("BlockMapping");
  }
  return pair;
}

// The change that makes a setting's place, if the file has none yet, and the
// position to put the cursor at. An empty place is a line to write in.
export function wayTo(state, dotted) {
  const path = dotted.split(".");
  const whole = pairOf(state, path);
  if (whole) return { at: state.doc.lineAt(whole.from).to, changes: null };
  let depth = path.length - 1;
  let parent = null;
  while (depth > 0 && !(parent = pairOf(state, path.slice(0, depth)))) depth--;
  const rest = path.slice(depth);
  const indent = (n) => "  ".repeat(n);
  let from = state.doc.length;
  if (parent) {
    from = parent.to;
    // The pair ends where its text ends; the new lines go on the next line.
    from = state.doc.lineAt(from).from === from && from > 0 ? from - 1 : state.doc.lineAt(from).to;
  } else {
    while (from > 0 && state.sliceDoc(from - 1, from) === "\n") from--;
  }
  const lead = from === 0 ? "" : parent ? "\n" : "\n\n";
  const body = rest.map((k, i) => indent(depth + i) + k + ":").join("\n") + "\n" + indent(path.length);
  const insert = lead + body;
  return { at: from + insert.length, changes: { from, insert } };
}
