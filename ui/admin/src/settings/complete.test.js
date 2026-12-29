import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { complete } from "./complete.js";

const schema = JSON.parse(readFileSync(new URL("../../../../internal/config/torhaus.schema.json", import.meta.url)));
const known = { secrets: ["github-push", "other/one"], models: { "http://m/v1": ["general", "small"] }, branches: { proj: ["main", "candidate"] } };
const file = `inference:
  qwen:
    base_url: http://m/v1
    model: general
  gemma:
    base_url: http://n/v1
    model: g4
`;
// "|" is the cursor. Returns the labels, and the file after the first option
// (or the one asked for) was taken.
const ask = (text, pick) => {
  const lines = text.slice(0, text.indexOf("|")).split("\n");
  const doc = text.replace("|", "");
  const r = complete(schema, doc, lines.length - 1, lines.at(-1).length, known);
  if (!r) return { labels: [] };
  const o = pick ? r.options.find((x) => x.label === pick) : r.options[0];
  const all = doc.split("\n");
  const i = lines.length - 1;
  all[i] = all[i].slice(0, r.from) + (o?.apply ?? "") + all[i].slice(r.to);
  return { labels: r.options.map((x) => x.label), after: all.slice(i).join("\n"), options: r.options };
};

// Reported by Boris on 2026-12-29: agents/worker/inference did not offer qwen.
test("an agent's inference offers the models of the file", () => {
  const a = ask(file + "agents:\n  worker:\n    inference: |\n", "qwen");
  assert.deepEqual(a.labels, ["qwen", "gemma"]);
  assert.equal(a.after, "    inference: qwen\n");
  assert.equal(a.options[0].detail, "general");
  assert.deepEqual(ask(file + "trusted:\n  inference: ge|\n").labels, ["qwen", "gemma"]);
});

test("a value that is there is replaced whole, and nothing is offered twice", () => {
  assert.equal(ask(file + "agents:\n  worker:\n    inference: qw|en\n", "gemma").after, "    inference: gemma\n");
  assert.equal(ask(file + "agents:\n  worker:\n    inference:|\n", "gemma").after, "    inference: gemma\n");
});

test("allowed words, with quotes where YAML needs them", () => {
  assert.equal(ask("inference:\n  m:\n    thinking: |\n", "on").after, '    thinking: "on"\n');
  assert.deepEqual(ask("packages:\n  enabled: |\n").labels, ["true", "false"]);
  assert.equal(ask("agents:\n  worker:\n    harness:\n      agent:\n        tool_use_enforcement: |\n", "true").after, "        tool_use_enforcement: true\n");
  assert.deepEqual(ask("packages:\n  newer_versions: h|\n").labels, ["hide", "ask"]);
  assert.equal(ask("packages:\n  cooldown_days: |\n").after, "  cooldown_days: 7\n");
});

test("names the installation knows: secrets, models of an endpoint, branches", () => {
  assert.deepEqual(ask("git:\n  remotes:\n    - name: proj\n      secret: |\n").labels, ["github-push", "other/one"]);
  assert.deepEqual(ask("inference:\n  a:\n    base_url: http://m/v1\n    model: |\n").labels, ["general", "small"]);
  const b = "git:\n  remotes:\n    - name: proj\n      push:\n        branches: ";
  assert.deepEqual(ask(b + "[|]\n").labels, ["main", "candidate"]);
  assert.equal(ask(b + "[main, ca|]\n", "candidate").after, "        branches: [main, candidate]\n");
  assert.deepEqual(ask(b + "\n          - |\n").labels, ["main", "candidate"]);
});

test("the settings of a section that are not there yet", () => {
  const a = ask(file + "agents:\n  worker:\n    inference: qwen\n    |\n", "sandbox");
  assert.ok(!a.labels.includes("inference") && a.labels.includes("prompt"), a.labels.join());
  assert.equal(a.after, "    sandbox:\n      \n");
  assert.equal(ask("agents:\n  worker:\n    pro|\n", "prompt").after, "    prompt: |\n      \n");
  assert.ok(ask("|").labels.includes("agents"));
});

test("a new model and a new repository are offered as a whole", () => {
  assert.equal(ask("inference:\n  |\n", "new model").after, "  my-model:\n    base_url: http://127.0.0.1:8000/v1\n    model: \n");
  assert.equal(ask("git:\n  remotes:\n    |\n", "- new entry").after, "    - name: \n      url: \n");
});

test("inside a text nothing is offered", () => {
  assert.deepEqual(ask("agents:\n  worker:\n    prompt: |\n      You are a |tester\n".replace("prompt: |", "prompt: >")).labels, []);
});
