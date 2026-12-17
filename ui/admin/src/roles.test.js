import test from "node:test";
import assert from "node:assert/strict";
import { roleOf } from "./roles.js";

test("the edge is a wall and the gateway is an arch", () => {
  assert.equal(roleOf({ id: "edge", kind: "door" }), "wall");
  assert.equal(roleOf({ id: "gateway", kind: "door" }), "gate");
});

test("research is not drawn as the harness", () => {
  assert.equal(roleOf({ id: "research", kind: "agent" }), "search");
  assert.equal(roleOf({ id: "harness", kind: "agent" }), "agent");
});

test("the model is a chip, and any other outside thing is a cloud", () => {
  assert.equal(roleOf({ id: "model", kind: "outside" }), "model");
  assert.equal(roleOf({ id: "elsewhere", kind: "outside" }), "cloud");
});

test("a kind with no special id still has a silhouette", () => {
  assert.equal(roleOf({ id: "synapse", kind: "store" }), "store");
  assert.equal(roleOf({ id: "human", kind: "human" }), "person");
  assert.equal(roleOf({ id: "vm-a", kind: "vm" }), "rack");
  assert.equal(roleOf({ kind: "hold" }), "filter");
  assert.equal(roleOf({}), "filter");
});
