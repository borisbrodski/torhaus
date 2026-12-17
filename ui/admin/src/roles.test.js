import test from "node:test";
import assert from "node:assert/strict";
import { roleOf, ROLE_HUE } from "./roles.js";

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

test("a demo script is not drawn as an agent", () => {
  assert.equal(roleOf({ id: "agent-a", kind: "script" }), "script");
});

test("the trusted model is told apart from the agents' model", () => {
  assert.equal(roleOf({ id: "trusted-model", kind: "outside" }), "judge");
  assert.equal(roleOf({ id: "model", kind: "outside" }), "model");
});

test("the watchman has a silhouette of its own", () => {
  assert.equal(roleOf({ id: "watchman", kind: "watch" }), "watch");
});

test("every role has a hue, and no two families share one", () => {
  const roles = ["person", "wall", "gate", "filter", "store", "agent", "search", "script", "rack", "model", "judge", "watch", "cloud"];
  for (const r of roles) assert.ok(ROLE_HUE[r], "no hue for " + r);
  // green, amber and red are state, never a role
  for (const r of roles) assert.ok(!["#4ade80", "#fbbf24", "#f87171"].includes(ROLE_HUE[r]));
  assert.notEqual(ROLE_HUE.model, ROLE_HUE.judge);
  assert.notEqual(ROLE_HUE.agent, ROLE_HUE.script);
});
