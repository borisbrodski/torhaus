import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { entries, at, name, rule, missing, models, users, find } from "./lines.js";

const schema = JSON.parse(readFileSync(new URL("../../../../internal/config/torhaus.schema.json", import.meta.url)));

const text = `# A comment: not a setting
inference:
  qwen: # the big one
    base_url: http://127.0.0.1:27010/v1
    model: general
    thinking: "on"

agents:
  worker:
    inference: qwen
    prompt: |
      You are: the tester.

      - look: here

    task_hours: 12
constitution: |
  1. No secrets.
packages:
  maven: ['https://a/',
    'https://b/']
git:
  remotes:
    - name: migace
      push:
        branches:
          - candidate
    - name: other
  review:
    trusted_model: true
`;
const es = entries(text);
const names = es.map((e) => name(e.path));
const lineOf = (s) => text.split("\n").findIndex((l) => l.includes(s));

test("every setting has its path, and a text's lines are not settings", () => {
  assert.deepEqual(names, [
    "inference", "inference.qwen", "inference.qwen.base_url", "inference.qwen.model", "inference.qwen.thinking",
    "agents", "agents.worker", "agents.worker.inference", "agents.worker.prompt", "agents.worker.task_hours",
    "constitution", "packages", "packages.maven",
    "git", "git.remotes", "git.remotes.0", "git.remotes.0.name", "git.remotes.0.push", "git.remotes.0.push.branches", "git.remotes.0.push.branches.0",
    "git.remotes.1", "git.remotes.1.name", "git.review", "git.review.trusted_model",
  ]);
  assert.equal(find(es, ["inference", "qwen", "base_url"]).value, "http://127.0.0.1:27010/v1");
  assert.equal(find(es, ["inference", "qwen"]).value, "");
});

test("a setting ends with its last line, not with the empty lines behind it", () => {
  assert.equal(find(es, ["agents", "worker", "prompt"]).end, lineOf("look: here"));
  assert.equal(find(es, ["inference"]).end, lineOf("thinking"));
  assert.equal(find(es, ["packages", "maven"]).end, lineOf("https://b/"));
  assert.equal(find(es, ["git", "remotes", 0]).end, lineOf("- candidate"));
});

test("a list may stand as far left as its key", () => {
  assert.deepEqual(entries("git:\n  remotes:\n  - name: a\n    fetch: true\n  - name: b\n  review: {}\n").map((e) => name(e.path)), [
    "git", "git.remotes", "git.remotes.0", "git.remotes.0.name", "git.remotes.0.fetch", "git.remotes.1", "git.remotes.1.name", "git.review",
  ]);
});

test("the cursor knows its setting, in a text, in a list and on an empty line", () => {
  const where = (needle, ch) => name(at(es, text, lineOf(needle), ch).path);
  assert.equal(where("task_hours", 6), "agents.worker.task_hours");
  assert.equal(where("look: here", 9), "agents.worker.prompt");
  assert.equal(where("https://b/", 6), "packages.maven");
  assert.equal(where("- name: migace", 14), "git.remotes.0.name");
  assert.deepEqual(at(es, text, 0, 3), { path: [], into: true });
  const half = "agents:\n  worker:\n    inference: a\n    \n  \n\n";
  const hs = entries(half);
  assert.deepEqual(at(hs, half, 3, 4), { path: ["agents", "worker"], into: true });
  assert.deepEqual(at(hs, half, 4, 2), { path: ["agents"], into: true });
  assert.deepEqual(at(hs, half, 5, 0), { path: [], into: true });
  const typing = "agents:\n  worker:\n    inference: a\n    ta\n";
  assert.deepEqual(at(entries(typing), typing, 3, 6), { path: ["agents", "worker"], into: true });
});

test("the schema's rule is found through names, lists and references", () => {
  assert.match(rule(schema, ["inference", "qwen", "temperature"]).description, /How freely/);
  assert.match(rule(schema, ["git", "remotes", 0, "secret"]).description, /keystore/);
  assert.equal(rule(schema, ["agents", "worker", "model", "thinking"]).enum.length, 2);
  assert.equal(rule(schema, ["nothing"]), null);
});

test("what a section does not have yet can be offered", () => {
  const m = missing(schema, es, ["agents", "worker"]).map((x) => x.key);
  assert.ok(m.includes("sandbox") && !m.includes("inference") && !m.includes("prompt"), m.join(","));
  assert.ok(missing(schema, es, []).some((x) => x.key === "firewall"));
  assert.ok(missing(schema, es, ["git", "remotes", 1]).find((x) => x.key === "url").required);
});

test("models and who uses them", () => {
  assert.deepEqual(models(es), ["qwen"]);
  assert.deepEqual(users(es, "qwen"), [["agents", "worker", "inference"]]);
});

test("every setting has words for the help panel", () => {
  const bare = [];
  const walk = (n, path) => {
    if (n.$ref) return;
    if (path.length && !n.description) bare.push(path.join("."));
    for (const [k, v] of Object.entries(n.properties ?? {})) walk(v, [...path, k]);
    if (typeof n.additionalProperties === "object") walk(n.additionalProperties, [...path, "*"]);
    if (n.items?.properties) for (const [k, v] of Object.entries(n.items.properties)) walk(v, [...path, 0, k]);
  };
  walk(schema, []);
  for (const [k, v] of Object.entries(schema.definitions)) walk({ ...v, description: "-" }, [k]);
  assert.deepEqual(bare, []);
});
