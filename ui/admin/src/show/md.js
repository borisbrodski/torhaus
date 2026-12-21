// md: the Markdown an agent wrote, shown formatted, as Matrix shows it since
// 2026-12-21. The same marks as the firewall's markdownHTML (Go). It never
// parses HTML: the agent's words stay strings in the tree and become text
// nodes, so nothing it wrote can become markup on a page with approve buttons.

const node = (tag, kids = [], more = {}) => ({ tag, ...more, kids });

const HEADING = /^(#{1,6})\s+(.*?)\s*#*$/;
const RULE = /^(-{3,}|\*{3,}|_{3,}|={3,})$/;
const BULLET = /^\s*[-*+]\s+(.*)$/;
const NUMBER = /^\s*\d{1,3}[.)]\s+(.*)$/;
const TABLE_LINE = /^\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)*\|?$/;
// code, a link, an address, bold, italics: the first that matches wins
const INLINE = /`([^`]+)`|\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)|(https?:\/\/[^\s<]+)|\*\*([^*]+)\*\*|(^|[^*\w])\*([^*\s][^*]*)\*/;

export function inline(s) {
  const out = [];
  const text = (x) => {
    if (!x) return;
    if (typeof out.at(-1) === "string") out[out.length - 1] += x;
    else out.push(x);
  };
  while (s) {
    const m = INLINE.exec(s);
    if (!m) { text(s); break; }
    text(s.slice(0, m.index));
    if (m[1] != null) out.push(node("code", [m[1]]));
    else if (m[2] != null) out.push(node("a", [m[2]], { href: m[3] }));
    else if (m[4] != null) out.push(node("a", [m[4]], { href: m[4] }));
    else if (m[5] != null) out.push(node("strong", inline(m[5])));
    else { text(m[6]); out.push(node("em", inline(m[7]))); }
    s = s.slice(m.index + m[0].length);
  }
  return out;
}

const lines = (rows) => rows.flatMap((r, i) => (i ? [node("br"), ...inline(r)] : inline(r)));
const cells = (row) => row.trim().replace(/^\|/, "").replace(/\|$/, "").split("|").map((c) => c.trim());

export function mdTree(text) {
  const ls = String(text ?? "").replace(/\r\n/g, "\n").split("\n");
  const out = [];
  let para = [];
  const flush = () => { if (para.length) out.push(node("p", lines(para))); para = []; };
  for (let i = 0; i < ls.length; i++) {
    const l = ls[i], t = l.trim();
    if (!t) flush();
    else if (t.startsWith("```")) {
      flush();
      const code = [];
      for (i++; i < ls.length && !ls[i].trim().startsWith("```"); i++) code.push(ls[i]);
      out.push(node("pre", [node("code", [code.join("\n")])]));
    } else if (RULE.test(t)) { flush(); out.push(node("hr")); }
    else if (HEADING.test(t)) {
      flush();
      const m = HEADING.exec(t);
      out.push(node("h" + m[1].length, inline(m[2])));
    } else if (BULLET.test(l) || NUMBER.test(l)) {
      flush();
      const re = NUMBER.test(l) ? NUMBER : BULLET;
      const items = [];
      for (; i < ls.length && re.test(ls[i]); i++) items.push(node("li", inline(re.exec(ls[i])[1])));
      i--;
      out.push(node(re === NUMBER ? "ol" : "ul", items));
    } else if (t.startsWith(">")) {
      flush();
      const q = [];
      for (; i < ls.length && ls[i].trim().startsWith(">"); i++) q.push(ls[i].trim().slice(1).trim());
      i--;
      out.push(node("blockquote", lines(q)));
    } else if (t.includes("|") && i + 1 < ls.length && TABLE_LINE.test(ls[i + 1].trim())) {
      flush();
      const head = node("thead", [node("tr", cells(t).map((c) => node("th", inline(c))))]);
      const rows = [];
      for (i += 2; i < ls.length && ls[i].includes("|") && ls[i].trim(); i++) rows.push(node("tr", cells(ls[i]).map((c) => node("td", inline(c)))));
      i--;
      out.push(node("table", [head, node("tbody", rows)]));
    } else para.push(t);
  }
  flush();
  return out;
}

// mdNodes builds the elements. Only the tag names above are made, the only
// attribute is a web address, and every word goes in as a text node.
export function mdNodes(text, doc = document) {
  const build = (n) => {
    if (typeof n === "string") return doc.createTextNode(n);
    const e = doc.createElement(n.tag);
    if (n.href) {
      e.setAttribute("href", n.href);
      e.setAttribute("target", "_blank");
      e.setAttribute("rel", "noopener noreferrer");
    }
    for (const k of n.kids) e.appendChild(build(k));
    return e;
  };
  return mdTree(text).map(build);
}

// mdPlain: the words alone, for a one-line preview.
export const mdPlain = (text) => {
  const words = (kids) => kids.map((k) => (typeof k === "string" ? k : k.tag === "br" ? " " : words(k.kids))).join("");
  return mdTree(text).map((n) => (n.tag === "ul" || n.tag === "ol" ? n.kids.map((li) => words(li.kids)).join(" ") : words(n.kids))).filter(Boolean).join(" ").replace(/\s+/g, " ").trim();
};
