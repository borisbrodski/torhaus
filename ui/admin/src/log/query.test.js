import { test } from "node:test";
import assert from "node:assert/strict";
import { address, toggled } from "./query.js";

test("only what is set goes into the search", () => {
  assert.equal(address("/log", { text: "  ", origins: [], levels: [] }), "/log");
  assert.equal(address("/log", { text: "push 63", origins: ["git", "gateway"], levels: ["warn"] }, { before: 7 }), "/log?q=push+63&origin=git&origin=gateway&level=warn&before=7");
});

test("a time without a zone is the browser's own, sent in UTC", () => {
  const want = new Date("2026-12-29T13:00").toISOString().replace(".000Z", "Z");
  assert.equal(new URLSearchParams(address("/log", { from: "2026-12-29T13:00" }).split("?")[1]).get("from"), want);
  assert.equal(address("/log", { from: "nonsense" }), "/log");
});

test("a filter goes on and off", () => {
  assert.deepEqual(toggled(["a"], "b"), ["a", "b"]);
  assert.deepEqual(toggled(["a", "b"], "a"), ["b"]);
});
