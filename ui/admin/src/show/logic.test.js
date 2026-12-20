import test from "node:test";
import assert from "node:assert/strict";
import { legs, routeOf, say, tag, tone, demoScript, PLACES, describe, modelTitle } from "./logic.js";

const near = (p, q) => Math.abs(p[0] - q[0]) < 1 && Math.abs(p[1] - q[1]) < 1;

test("a message between the two agents runs through the firewall", () => {
  const l = legs({ kind: "message", from: "harness", to: "research", outcome: "passed" });
  assert.equal(l.length, 2);
  assert.ok(near(l[0].at(-1), PLACES.wall), "the first leg ends at the wall");
  assert.ok(near(l[1][0], PLACES.wall), "the second leg starts there");
});

test("a report to the human leaves through the wall and the gate", () => {
  const r = routeOf({ kind: "message", from: "harness", to: "human", outcome: "passed" });
  assert.ok(r.some((p) => near(p, PLACES.wall)));
  assert.ok(r.some((p) => near(p, PLACES.gate)));
});

test("a refused fetch turns round at the airlock and never reaches the web", () => {
  const r = routeOf({ kind: "fetch", from: "research", to: "web", outcome: "refused" });
  assert.ok(Math.max(...r.map((p) => p[0])) <= PLACES.lockWeb[0]);
  const ok = routeOf({ kind: "fetch", from: "research", to: "web", outcome: "ok" });
  assert.ok(Math.max(...ok.map((p) => p[0])) > PLACES.lockWeb[0]);
});

test("every event of the scripted run can be drawn or said", () => {
  for (const ev of demoScript()) {
    assert.ok(legs(ev).length > 0 || say(ev) !== "", JSON.stringify(ev));
  }
});

test("a held message says so, in words a visitor understands", () => {
  const s = say({ kind: "message", from: "harness", to: "research", outcome: "held", label: "secret-pattern" });
  assert.match(s, /STOPPED AT THE FIREWALL/);
  assert.match(s, /password/);
  assert.match(s, /human decides/);
  assert.equal(tone({ kind: "message", outcome: "held" }), "held");
  assert.equal(tag({ kind: "message", from: "research", to: "harness" }), "ANSWER");
});

test("an unknown rule is not given a made-up reason", () => {
  const s = say({ kind: "message", from: "harness", to: "human", outcome: "held", label: "some-new-rule" });
  assert.match(s, /a rule matched/);
});

test("a typed reply goes to the trusted model and comes back: four legs", () => {
  const l = legs({ kind: "judge", from: "hold", to: "judge", outcome: "reject" });
  assert.equal(l.length, 4);
  assert.equal(l[0][0][0], PLACES.wall[0], "it leaves the wall");
  assert.ok(near(l[0].at(-1), l[1][0]), "the legs join at the trusted line");
  assert.ok(Math.abs(l[1].at(-1)[0] - PLACES.trusted[0]) < 80, "the second leg ends at the trusted model");
  assert.ok(near(l[3].at(-1), l[0][0]), "and it ends where it began");
});

const SNAP = {
  actions: "open",
  counts: { held: 2, approved: 3, rejected: 1 },
  nodes: [
    { id: "harness", unit: "torhaus-harness.service", agent: "hermes", state: "up", activity: "busy", label: "Harness", facts: { sandbox: "podman, --network=none" } },
    { id: "research", unit: "torhaus-research.service", agent: "research", state: "halted", label: "Research" },
    { id: "harness-proxy", unit: "torhaus-harness-proxy.service", state: "up", label: "Harness proxy" },
    { id: "edge", unit: "torhaus-edge.service", state: "up", label: "Edge" },
    { id: "watchman", unit: "torhaus-watch.service", state: "up", label: "Watchman" },
    { id: "gateway", unit: "torhaus-gateway.service", state: "down", label: "Gateway" },
    { id: "model", state: "up", trust: "untrusted", facts: { model: "general", "the service says it serves": "general", "behind that name": "/models/qwen4" } },
    { id: "trusted-model", state: "down", trust: "trusted", facts: { model: "gemma-4-26b-moe" } },
  ],
};

test("a block that is clicked says what it is, how it is, and what can be done", () => {
  const a = describe("harness", SNAP);
  assert.equal(a.state.word, "WORKING");
  assert.deepEqual(a.actions.map((x) => [x.kind, x.name, x.verb]), [["agents", "hermes", "stop"]]);
  assert.ok(a.facts.some(([k, v]) => k === "sandbox" && v.includes("network=none")));
  assert.ok(a.text.length > 40);

  const r = describe("research", SNAP);
  assert.equal(r.state.word, "STOPPED BY A HUMAN");
  assert.deepEqual(r.actions.map((x) => [x.kind, x.name, x.verb]), [["agents", "research", "start"]]);

  const w = describe("wall", SNAP);
  assert.deepEqual(w.actions.map((x) => [x.kind, x.name, x.verb]), [["units", "torhaus-harness-proxy.service", "stop"]]);
  assert.ok(w.facts.some(([k, v]) => /waiting/.test(k) && v === "2"));

  const g = describe("lockModel", SNAP);
  assert.equal(g.state.word, "DOWN");
  assert.equal(g.actions[0].verb, "start");
});

test("the gate and the watchman have no buttons, and the panel says why", () => {
  for (const st of ["gate", "watch"]) {
    const d = describe(st, SNAP);
    assert.equal(d.actions.length, 0);
    assert.ok(d.why, st);
  }
});

test("an inference service says which side it is on and whether it answers", () => {
  const m = describe("model", SNAP);
  assert.equal(m.trust, "untrusted");
  assert.equal(m.state.word, "ANSWERS");
  assert.equal(m.actions.length, 0);
  assert.equal(modelTitle(SNAP.nodes[6]), "GENERAL · QWEN4");
  const t = describe("trusted", SNAP);
  assert.equal(t.trust, "trusted");
  assert.equal(t.state.word, "DOES NOT ANSWER");
  assert.equal(modelTitle(SNAP.nodes[7]), "GEMMA-4-26B-MOE");
});

test("a part this installation does not have is said to be missing, and nothing is offered", () => {
  const d = describe("lockWeb", SNAP);
  assert.equal(d.state.word, "NOT INSTALLED");
  assert.equal(d.actions.length, 0);
  const sim = describe("harness", null);
  assert.equal(sim.state.word, "");
  assert.equal(sim.actions.length, 0);
});
