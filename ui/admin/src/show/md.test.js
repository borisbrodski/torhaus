import test from "node:test";
import assert from "node:assert/strict";
import { mdTree, mdPlain } from "./md.js";

// The held message in the dialog is shown formatted, as in Matrix
// (2026-12-21). The tree holds the agent's words only as strings: they become
// text nodes, never markup.

test("headings, paragraphs, lists, quotes and rules", () => {
  assert.deepEqual(mdTree("# Bericht\n\nDie **drei** Hotels, *alle* zu Fuß:\n\n1. Sacher, Tel. `+43 662`\n2. Bristol\n\n- eins\n\n> Liebe Damen\n> und Herren\n\n---\nEnde\nund aus"), [
    { tag: "h1", kids: ["Bericht"] },
    { tag: "p", kids: ["Die ", { tag: "strong", kids: ["drei"] }, " Hotels, ", { tag: "em", kids: ["alle"] }, " zu Fuß:"] },
    { tag: "ol", kids: [{ tag: "li", kids: ["Sacher, Tel. ", { tag: "code", kids: ["+43 662"] }] }, { tag: "li", kids: ["Bristol"] }] },
    { tag: "ul", kids: [{ tag: "li", kids: ["eins"] }] },
    { tag: "blockquote", kids: ["Liebe Damen", { tag: "br", kids: [] }, "und Herren"] },
    { tag: "hr", kids: [] },
    { tag: "p", kids: ["Ende", { tag: "br", kids: [] }, "und aus"] },
  ]);
});

test("markup the agent wrote stays text", () => {
  const tree = mdTree('<img src=x onerror=alert(1)> [x](javascript:alert(1))');
  assert.deepEqual(tree, [{ tag: "p", kids: ["<img src=x onerror=alert(1)> [x](javascript:alert(1))"] }]);
});

test("links only to the web, and an underscore in an address is no emphasis", () => {
  assert.deepEqual(mdTree("[Wikivoyage](https://de.wikivoyage.org/wiki/A_b) und https://x.org/a_b_c"), [
    { tag: "p", kids: [{ tag: "a", href: "https://de.wikivoyage.org/wiki/A_b", kids: ["Wikivoyage"] }, " und ", { tag: "a", href: "https://x.org/a_b_c", kids: ["https://x.org/a_b_c"] }] },
  ]);
});

test("code blocks and tables", () => {
  assert.deepEqual(mdTree("```\na < b\n**nicht**\n```\n| Hotel | Tel |\n|---|---|\n| Sacher | 1 |"), [
    { tag: "pre", kids: [{ tag: "code", kids: ["a < b\n**nicht**"] }] },
    { tag: "table", kids: [
      { tag: "thead", kids: [{ tag: "tr", kids: [{ tag: "th", kids: ["Hotel"] }, { tag: "th", kids: ["Tel"] }] }] },
      { tag: "tbody", kids: [{ tag: "tr", kids: [{ tag: "td", kids: ["Sacher"] }, { tag: "td", kids: ["1"] }] }] },
    ] },
  ]);
});

test("the short preview has the words without the marks", () => {
  assert.equal(mdPlain("# Bericht\n\n**Zielort:** Großer Saal, `Tel` *bald*\n- eins\n> Liebe Frau"), "Bericht Zielort: Großer Saal, Tel bald eins Liebe Frau");
});
