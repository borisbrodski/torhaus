import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createService } from "./yamlService.js";

const schema = JSON.parse(readFileSync(new URL("../../../../internal/config/torhaus.schema.json", import.meta.url)));
const svc = createService(schema);

test("a misspelt key is a problem on its line", async () => {
  const d = await svc.validate("inference:\n  m:\n    base_url: http://x/v1\n    model: general\n    temprature: 0.3\n");
  assert.ok(d.some((x) => x.range.start.line === 4), JSON.stringify(d));
});

test("a wrong type is a problem", async () => {
  const d = await svc.validate("firewall:\n  reject_limit: many\n");
  assert.ok(d.some((x) => x.range.start.line === 1), JSON.stringify(d));
});

test("a fence key in extra is a problem", async () => {
  const d = await svc.validate("agents:\n  worker:\n    harness:\n      extra:\n        model: {}\n");
  assert.ok(d.length > 0, JSON.stringify(d));
});

test("a good file has no problems", async () => {
  const d = await svc.validate("inference:\n  m:\n    base_url: http://x/v1\n    model: general\n    temperature: 0.3\nagents:\n  worker:\n    inference: m\n    harness:\n      extra:\n        anything: [1, 2]\n");
  assert.deepEqual(d, []);
});

test("hover shows the schema's words", async () => {
  const h = await svc.hover("inference:\n  m:\n    base_url: http://x/v1\n    model: general\n    temperature: 0.3\n", { line: 4, character: 6 });
  assert.match(JSON.stringify(h.contents), /How freely the model writes/);
});

test("completion offers the settings of a section", async () => {
  const c = await svc.complete("agents:\n  worker:\n    \n", { line: 2, character: 4 });
  const labels = c.items.map((i) => i.label);
  assert.ok(labels.includes("inference") && labels.includes("sandbox") && labels.includes("prompt"), labels.join(","));
});

test("hover is the setting's own words: no title of the whole file, no source line, no escapes", async () => {
  const h = await svc.hover("agents:\n  worker:\n    harness:\n      extra: {}\n", { line: 3, character: 8 });
  const md = h.contents.value;
  assert.doesNotMatch(md, /Torhaus installation|Source:|\\[`*]/, md);
  assert.match(md, /\*\*not checked by Torhaus\*\*/);
});
