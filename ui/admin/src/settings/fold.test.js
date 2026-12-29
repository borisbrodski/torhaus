import { test } from "node:test";
import assert from "node:assert/strict";
import { EditorState } from "@codemirror/state";
import { yaml } from "@codemirror/lang-yaml";
import { sections, sectionsAt, wayTo } from "./fold.js";

const text = `# The settings.
model:
  name: general
  thinking: "on"
git:
  remotes:
    - name: migace
      push:
        branches: [candidate]
keystore:
  enabled: true
note: one line
`;
const state = EditorState.create({ doc: text, extensions: [yaml()] });
const shown = (st) => {
  let out = "";
  let at = 0;
  for (const r of sections(st)) {
    out += st.sliceDoc(at, r.from) + "…";
    at = r.to;
  }
  return out + st.sliceDoc(at);
};

test("closed, the file shows its top sections and nothing below them", () => {
  assert.equal(shown(state), "# The settings.\nmodel:…\ngit:…\nkeystore:…\nnote: one line\n");
});

test("a problem opens the section it is in, and no other", () => {
  const at = text.indexOf("branches");
  const open = sectionsAt(state, [at]);
  assert.equal(open.length, 1);
  assert.ok(state.sliceDoc(open[0].from, open[0].to).includes("migace"));
  assert.deepEqual(sectionsAt(state, [text.indexOf("note")]), []);
});

test("an empty or broken file has no sections and does not fail", () => {
  for (const doc of ["", ": : [\n", "- a\n- b\n"]) assert.deepEqual(sections(EditorState.create({ doc, extensions: [yaml()] })), []);
});

const at = (doc, path) => {
  const st = EditorState.create({ doc, extensions: [yaml()] });
  const w = wayTo(st, path);
  const next = w.changes ? st.update({ changes: w.changes }).state.doc.toString() : doc;
  return { next, line: next.slice(0, w.at).split("\n").pop() };
};

test("a part that is in the file is found where it stands", () => {
  assert.deepEqual(at(text, "git"), { next: text, line: "git:" });
  assert.deepEqual(at(text, "model.thinking"), { next: text, line: '  thinking: "on"' });
});

test("a part that is not there yet gets its place, and the rest stays", () => {
  const { next, line } = at("firewall:\n  reject_limit: 5\n", "packages");
  assert.equal(next.trimEnd(), "firewall:\n  reject_limit: 5\n\npackages:");
  assert.equal(line, "  ");
});

test("a place inside a section that exists goes into that section", () => {
  const { next, line } = at("agents:\n  worker:\n    inference: a\ngit:\n  remotes: []\n", "agents.research");
  assert.equal(next, "agents:\n  worker:\n    inference: a\n  research:\n    \ngit:\n  remotes: []\n");
  assert.equal(line, "    ");
});

test("an empty file is a place too", () => {
  assert.equal(at("", "agents.worker").next, "agents:\n  worker:\n    ");
});
