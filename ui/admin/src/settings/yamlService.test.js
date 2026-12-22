import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createService } from "./yamlService.js";

const schema = JSON.parse(readFileSync(new URL("../../../../internal/config/torhaus.schema.json", import.meta.url)));
const svc = createService(schema);

test("a misspelt key is a problem on its line", async () => {
  const d = await svc.validate("model:\n  name: general\n  temprature: 0.3\n");
  assert.ok(d.some((x) => x.range.start.line === 2), JSON.stringify(d));
});

test("a wrong type is a problem", async () => {
  const d = await svc.validate("vm:\n  vcpus: many\n");
  assert.ok(d.some((x) => x.range.start.line === 1), JSON.stringify(d));
});

test("a fence key in extra is a problem", async () => {
  const d = await svc.validate("hermes:\n  extra:\n    model: {}\n");
  assert.ok(d.length > 0, JSON.stringify(d));
});

test("a good file has no problems", async () => {
  const d = await svc.validate("model:\n  temperature: 0.3\nhermes:\n  extra:\n    anything: [1, 2]\n");
  assert.deepEqual(d, []);
});

test("hover shows the schema's words", async () => {
  const h = await svc.hover("model:\n  temperature: 0.3\n", { line: 1, character: 4 });
  assert.match(JSON.stringify(h.contents), /How freely the model writes/);
});

test("completion offers the settings of a section", async () => {
  const c = await svc.complete("vm:\n  \n", { line: 1, character: 2 });
  const labels = c.items.map((i) => i.label);
  assert.ok(labels.includes("memory_mb") && labels.includes("vcpus"), labels.join(","));
});

test("hover is the setting's own words: no title of the whole file, no source line, no escapes", async () => {
  const h = await svc.hover("hermes:\n  extra: {}\n", { line: 1, character: 4 });
  const md = h.contents.value;
  assert.doesNotMatch(md, /Torhaus installation|Source:|\\[`*]/, md);
  assert.match(md, /\*\*not checked by Torhaus\*\*/);
});
