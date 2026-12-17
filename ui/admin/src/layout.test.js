import test from "node:test";
import assert from "node:assert/strict";
import { layout } from "./layout.js";

test("nothing to draw is an empty picture", () => {
  assert.deepEqual(layout([], []), { placed: [], headers: [] });
});

test("the human stands to the left of the model", () => {
  const { placed } = layout(
    [
      { id: "model", kind: "outside", zone: "outside" },
      { id: "human", kind: "human", zone: "human" },
    ],
    [],
  );
  const x = Object.fromEntries(placed.map((p) => [p.node.id, p.x]));
  assert.ok(x.human < x.model);
});

test("a column moves to sit beside what it is joined to", () => {
  const { placed } = layout(
    [
      { id: "top", kind: "hold", zone: "hold" },
      { id: "bot", kind: "hold", zone: "hold" },
      { id: "a", kind: "agent", zone: "agents" },
      { id: "b", kind: "agent", zone: "agents" },
    ],
    [
      { from: "a", to: "bot" },
      { from: "b", to: "top" },
    ],
  );
  const y = Object.fromEntries(placed.map((p) => [p.node.id, p.y]));
  assert.ok(y.bot < y.top);
  assert.ok(y.a < y.b);
});

test("an unknown kind is still drawn", () => {
  const { placed, headers } = layout([{ id: "x", kind: "nope" }], []);
  assert.equal(placed.length, 1);
  assert.equal(headers.length, 1);
  assert.equal(headers[0].label, "the hold");
});

test("a zone with nothing in it grows no column", () => {
  const { headers } = layout([{ id: "human", kind: "human", zone: "human" }], []);
  assert.deepEqual(
    headers.map((h) => h.label),
    ["the human"],
  );
});

test("demo scripts get a column of their own, left of the agents", () => {
  const { placed } = layout(
    [
      { id: "agent-a", kind: "script", zone: "demo" },
      { id: "harness", kind: "agent", zone: "agents" },
      { id: "synapse", kind: "store", zone: "store" },
    ],
    [],
  );
  const x = Object.fromEntries(placed.map((p) => [p.node.id, p.x]));
  assert.ok(x.synapse < x["agent-a"] && x["agent-a"] < x.harness);
});
