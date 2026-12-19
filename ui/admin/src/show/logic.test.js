import test from "node:test";
import assert from "node:assert/strict";
import { legs, routeOf, say, tag, tone, demoScript, PLACES } from "./logic.js";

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
