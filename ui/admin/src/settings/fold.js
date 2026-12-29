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
