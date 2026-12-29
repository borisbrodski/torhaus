import { test } from "node:test";
import assert from "node:assert/strict";
import { EditorState } from "@codemirror/state";
import { yaml } from "@codemirror/lang-yaml";
import { closedNow, wayTo } from "./fold.js";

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
const shown = (st, view) => {
  let out = "";
  let pos = 0;
  for (const r of closedNow(st, view)) {
    if (r.from < pos) continue; // inside one that is closed
    out += st.sliceDoc(pos, r.from) + "…";
    pos = r.to;
  }
  return out + st.sliceDoc(pos);
};

test("at first the file shows its sections and what is in them, and no more", () => {
  assert.equal(shown(state), `# The settings.
model:
  name: general
  thinking: "on"
git:
  remotes:…
keystore:
  enabled: true
note: one line
`);
});

test("a long text is closed wherever it stands, a short one is not", () => {
  const st = EditorState.create({ doc: "constitution: |\n  1\n  2\n  3\nagents:\n  worker:\n    prompt: |\n      a\n      b\n      c\n    note: |\n      a\n", extensions: [yaml()] });
  assert.deepEqual(closedNow(st).map((r) => r.id), ["constitution", "agents.worker", "agents.worker.prompt"]);
});

test("what was open stays open, and a new setting comes as at first", () => {
  const seen = { known: ["model", "git", "git.remotes", "git.remotes.0", "git.remotes.0.push", "keystore"], closed: ["keystore", "git.remotes.0.push"] };
  assert.deepEqual(closedNow(state, seen).map((r) => r.id), ["git.remotes.0.push", "keystore"]);
  const more = EditorState.create({ doc: "extra: 1\n" + text + "agents:\n  worker:\n    task_hours: 1\n", extensions: [yaml()] });
  assert.deepEqual(closedNow(more, seen).map((r) => r.id), ["git.remotes.0.push", "keystore", "agents.worker"]);
});

test("an empty or broken file has nothing to close and does not fail", () => {
  for (const doc of ["", ": : [\n", "- a\n- b\n"]) assert.deepEqual(closedNow(EditorState.create({ doc, extensions: [yaml()] })), []);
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
