import test from "node:test";
import assert from "node:assert/strict";
import { morph } from "./morph.js";

// A small stand-in for the DOM: only what morph touches.
class N {
  constructor(name, text) {
    this.nodeName = name;
    this.nodeType = name === "#text" ? 3 : 1;
    this.nodeValue = text ?? null;
    this.childNodes = [];
    this.attrs = new Map();
    this.parentNode = null;
    this.onclick = null;
  }
  getAttributeNames() { return [...this.attrs.keys()]; }
  getAttribute(k) { return this.attrs.get(k) ?? null; }
  setAttribute(k, v) { this.attrs.set(k, String(v)); }
  removeAttribute(k) { this.attrs.delete(k); }
  hasAttribute(k) { return this.attrs.has(k); }
  appendChild(c) { c.remove(); c.parentNode = this; this.childNodes.push(c); return c; }
  remove() { if (this.parentNode) this.parentNode.childNodes.splice(this.parentNode.childNodes.indexOf(this), 1); this.parentNode = null; }
  replaceWith(c) { const p = this.parentNode, i = p.childNodes.indexOf(this); c.remove(); p.childNodes[i] = c; c.parentNode = p; this.parentNode = null; }
}
const el = (name, attrs = {}, ...kids) => {
  const e = new N(name);
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
  for (const k of kids) e.appendChild(typeof k === "string" ? new N("#text", k) : k);
  return e;
};

test("a refresh with the same content keeps every node, so a selection and the scroll stay", () => {
  const old = el("div", {}, el("h2", {}, "AGENT"), el("p", { class: "note" }, "reads the web"));
  const text = old.childNodes[1].childNodes[0];
  morph(old, el("div", {}, el("h2", {}, "AGENT"), el("p", { class: "note" }, "reads the web")));
  assert.equal(old.childNodes[1].childNodes[0], text, "the text node is the same one");
});

test("a number that changed is written into the node that is there", () => {
  const old = el("dl", {}, el("dd", {}, "1.200 tokens"));
  const dd = old.childNodes[0];
  morph(old, el("dl", {}, el("dd", {}, "1.450 tokens")));
  assert.equal(old.childNodes[0], dd);
  assert.equal(dd.childNodes[0].nodeValue, "1.450 tokens");
});

test("attributes follow, and a click goes to the new handler", () => {
  const b = el("i", { style: "width: 10%" });
  const old = el("div", {}, b);
  const fresh = el("i", { style: "width: 40%", class: "x" });
  fresh.onclick = () => "new";
  morph(old, el("div", {}, fresh));
  assert.equal(old.childNodes[0], b);
  assert.equal(b.getAttribute("style"), "width: 40%");
  assert.equal(b.getAttribute("class"), "x");
  assert.equal(b.onclick(), "new");
});

test("another kind of node replaces the old one; extra nodes go, new ones come", () => {
  const old = el("ul", {}, el("li", {}, "a"), el("li", {}, "b"), el("li", {}, "c"));
  morph(old, el("ul", {}, el("p", {}, "none")));
  assert.equal(old.childNodes.length, 1);
  assert.equal(old.childNodes[0].nodeName, "p");
  morph(old, el("ul", {}, el("p", {}, "none"), el("li", {}, "d")));
  assert.equal(old.childNodes.length, 2);
});

test("what is marked data-keep is left alone, with all it holds", () => {
  const live = el("div", { class: "more" }, "messages");
  const old = el("div", {}, el("div", { "data-keep": "1" }, live));
  morph(old, el("div", {}, el("div", { "data-keep": "1" })));
  assert.equal(old.childNodes[0].childNodes[0], live);
});
