// Which parts of the settings file are closed when it opens: every top section,
// so the first look shows what an installation is made of.
import { ensureSyntaxTree, foldEffect, unfoldEffect, foldedRanges } from "@codemirror/language";

export function sections(state) {
  const tree = ensureSyntaxTree(state, state.doc.length, 1000);
  const top = tree?.topNode.getChild("Document")?.getChild("BlockMapping");
  if (!top) return [];
  const out = [];
  for (const pair of top.getChildren("Pair")) {
    const from = state.doc.lineAt(pair.from).to;
    const to = Math.min(pair.to, state.doc.length);
    if (to > from && state.sliceDoc(from, to).trim()) out.push({ from, to });
  }
  return out;
}

// The sections that hold one of these positions below their first line.
export function sectionsAt(state, positions) {
  return sections(state).filter((s) => positions.some((p) => p > s.from && p <= s.to));
}

export function closeSections(view) {
  const effects = sections(view.state).map((s) => foldEffect.of(s));
  if (effects.length) view.dispatch({ effects });
}

export function openSectionsAt(view, positions) {
  const hit = sectionsAt(view.state, positions);
  const effects = [];
  foldedRanges(view.state).between(0, view.state.doc.length, (from, to) => {
    if (hit.some((s) => s.from === from)) effects.push(unfoldEffect.of({ from, to }));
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
