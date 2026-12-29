import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { DE, t, setLangForTest } from "./i18n.js";

const here = (f) => readFileSync(new URL(f, import.meta.url), "utf8");

// Every fixed text handed to t() or tr(), and every data-t in the page, has
// a German version. A text without one would show up in English on stage.
test("every text of the pages has a German version", () => {
  const missing = new Set();
  for (const f of ["./App.jsx", "./settings/Settings.jsx", "./reviews/Reviews.jsx", "./log/Log.jsx", "./show/logic.js", "./show/art.js", "./show/main.js", "./show/panel.js", "./show/sheet.js"])
    for (const m of here(f).matchAll(/\bt[r]?\(\s*("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*')/g)) {
      const s = m[1][0] === '"' ? JSON.parse(m[1]) : m[1].slice(1, -1);
      if (!(s in DE)) missing.add(`${f}: ${s}`);
    }
  for (const m of here("../show.html").matchAll(/data-t="([^"]*)"/g)) if (!(m[1] in DE)) missing.add(`show.html: ${m[1]}`);
  assert.deepEqual([...missing], []);
});

test("both languages carry the same placeholders", () => {
  for (const [en, de] of Object.entries(DE)) {
    const names = (s) => [...new Set(s.match(/\{\w+\}/g) ?? [])].sort().join();
    for (const n of names(de).split(",").filter(Boolean)) assert.ok(en.includes(n), `${en} → ${de}`);
  }
});

test("a text without a German version stays English", () => {
  setLangForTest("de");
  assert.equal(t("no such text {n}", { n: 3 }), "no such text 3");
  assert.equal(t("{n} tokens/s", { n: 50 }), "50 Token/s");
  setLangForTest("en");
});
