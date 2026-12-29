import { test } from "node:test";
import assert from "node:assert/strict";
import { EditorState } from "@codemirror/state";
import { yaml } from "@codemirror/lang-yaml";
import { sections, sectionsAt } from "./fold.js";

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
