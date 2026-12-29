// The settings editor: CodeMirror with YAML, and the YAML language service in a
// worker for problems, hover help and completion. Hover text is the schema's
// Markdown, shown through the same text-only renderer as the agents' messages:
// no HTML from anywhere reaches the page.
import { EditorView, keymap, lineNumbers, highlightActiveLine, highlightActiveLineGutter, drawSelection, hoverTooltip } from "@codemirror/view";
import { EditorState } from "@codemirror/state";
import { defaultKeymap, history, historyKeymap, indentWithTab } from "@codemirror/commands";
import { syntaxHighlighting, HighlightStyle, indentOnInput, bracketMatching, foldGutter, codeFolding, foldKeymap } from "@codemirror/language";
import { tags } from "@lezer/highlight";
import { yaml } from "@codemirror/lang-yaml";
import { linter, lintGutter, forceLinting } from "@codemirror/lint";
import { autocompletion, completionKeymap, startCompletion } from "@codemirror/autocomplete";
import { foldEffect, unfoldEffect } from "@codemirror/language";
import { t } from "../i18n.js";
import { mdNodes } from "../show/md.js";
import { openAll, openAt, remember, show, wayTo } from "./fold.js";
import { at, entries, find, rule } from "./lines.js";
import { complete, opening } from "./complete.js";

// Colours of the admin page, readable on its dark blue.
const colours = HighlightStyle.define([
  { tag: [tags.propertyName, tags.definition(tags.propertyName)], color: "#35bdf6" },
  { tag: [tags.string, tags.special(tags.string)], color: "#a7f3d0" },
  { tag: [tags.number, tags.bool, tags.null, tags.atom], color: "#fbbf24" },
  { tag: [tags.comment, tags.lineComment], color: "#6b7fa0", fontStyle: "italic" },
  { tag: [tags.punctuation, tags.separator, tags.squareBracket, tags.brace], color: "#8da3c2" },
  { tag: [tags.keyword, tags.typeName, tags.meta], color: "#c4b5fd" },
]);

const SEVERITY = { 1: "error", 2: "warning", 3: "info", 4: "info" };

function client(schema) {
  const worker = new Worker(new URL("./yamlWorker.js", import.meta.url), { type: "module" });
  let next = 0;
  const waiting = new Map();
  worker.onmessage = ({ data }) => {
    const w = waiting.get(data.id);
    if (!w) return;
    waiting.delete(data.id);
    data.error ? w.reject(new Error(data.error)) : w.resolve(data.result);
  };
  const ask = (op, extra) =>
    new Promise((resolve, reject) => {
      const id = ++next;
      waiting.set(id, { resolve, reject });
      worker.postMessage({ id, op, ...extra });
    });
  const ready = ask("init", { schema });
  return {
    ask: (op, extra) => ready.then(() => ask(op, extra)),
    close: () => worker.terminate(),
  };
}

const toOffset = (doc, p) => Math.min(doc.line(Math.min(p.line + 1, doc.lines)).from + p.character, doc.length);
const toPosition = (doc, offset) => {
  const l = doc.lineAt(offset);
  return { line: l.number - 1, character: offset - l.from };
};
const markdown = (contents) => {
  if (typeof contents === "string") return contents;
  if (Array.isArray(contents)) return contents.map(markdown).join("\n\n");
  return contents?.value ?? "";
};

// serverProblems() gives what the admin service said at the last check or
// save: shown in the gutter next to the editor's own, marked as the server's.
//
// remembered is what was open and closed the last time; onFold gets it anew
// after every change. known() gives names that stand outside the file. onLook
// hears where the cursor is, and onProblems which lines have one.
export function createEditor(parent, { text, schema, remembered, known, onChange, onFold, onLook, onProblems, serverProblems }) {
  const ls = client(schema);
  const lint = linter(
    async (view) => {
      const doc = view.state.doc;
      const own = (await ls.ask("validate", { text: doc.toString() }).catch(() => [])) ?? [];
      const out = own.map((d) => ({
        from: toOffset(doc, d.range.start),
        to: Math.max(toOffset(doc, d.range.end), toOffset(doc, d.range.start) + 1),
        severity: SEVERITY[d.severity] ?? "error",
        message: d.message,
      }));
      for (const p of serverProblems?.() ?? []) {
        const l = doc.line(Math.min(Math.max(p.line, 1), doc.lines));
        out.push({ from: l.from, to: Math.max(l.to, l.from + 1), severity: "error", source: "admin", message: `${p.message}${p.path ? ` (${p.path})` : ""}` });
      }
      // A problem in a closed section would be a number without a place.
      if (view.state.doc === doc) {
        openAt(view, out.filter((d) => d.severity === "error").map((d) => d.from));
        onProblems?.([...new Set(out.map((d) => doc.lineAt(Math.min(d.from, doc.length)).number - 1))]);
      }
      return out.map((d) => ({ ...d, to: Math.min(d.to, doc.length), from: Math.min(d.from, doc.length) }));
    },
    { delay: 300 },
  );
  const hover = hoverTooltip(async (view, pos) => {
    const h = await ls.ask("hover", { text: view.state.doc.toString(), position: toPosition(view.state.doc, pos) }).catch(() => null);
    const md = h && markdown(h.contents);
    if (!md) return null;
    return {
      pos,
      above: true,
      create() {
        const dom = document.createElement("div");
        dom.className = "cm-yaml-hover msg-text md";
        dom.append(...mdNodes(md));
        return { dom };
      },
    };
  });
  // The page's own list first: it knows this file and this installation. The
  // YAML service answers where that has nothing to say.
  const offer = async (ctx) => {
    const doc = ctx.state.doc;
    const l = doc.lineAt(ctx.pos);
    const own = complete(schema, doc.toString(), l.number - 1, ctx.pos - l.from, known?.());
    if (own) {
      const typed = doc.sliceString(l.from + own.from, ctx.pos);
      const names = own.options[0].type === "property";
      if (!ctx.explicit && !typed && !asked) return null;
      asked = false;
      // Asked for, or on a value that is already whole: everything is shown.
      const all = !names && (ctx.explicit || own.options.some((o) => o.label === typed.replace(/^["']|["']$/g, "")));
      return {
        from: all ? ctx.pos : l.from + own.from,
        filter: !all,
        options: own.options.map((o) => ({
          label: o.label,
          detail: o.detail,
          type: o.type,
          boost: o.boost,
          info: o.info || undefined,
          apply: (view) => {
            const line = view.state.doc.lineAt(view.state.selection.main.head);
            const from = line.from + own.from;
            const to = Math.max(view.state.selection.main.head, Math.min(line.from + own.to, line.to));
            const inside = o.apply.endsWith("[]") ? -1 : 0;
            view.dispatch({ changes: { from, to, insert: o.apply }, selection: { anchor: from + o.apply.length + inside }, userEvent: "input.complete", scrollIntoView: true });
            if (names && /(: |\[\]|\n\s*(- )?)$/.test(o.apply)) again(view);
          },
        })),
      };
    }
    const word = ctx.matchBefore(/[\w.-]*/);
    if (!ctx.explicit && !word?.text) return null;
    const res = await ls.ask("complete", { text: doc.toString(), position: toPosition(doc, ctx.pos) }).catch(() => null);
    if (!res?.items?.length) return null;
    return {
      from: word ? word.from : ctx.pos,
      options: res.items.map((i) => ({
        label: i.label,
        apply: (i.textEdit?.newText ?? i.insertText ?? i.label).replace(/\$\{\d+:?([^}]*)\}|\$\d+/g, "$1"),
        detail: i.detail,
        info: markdown(i.documentation) || undefined,
        type: i.kind === 10 ? "property" : i.kind === 12 ? "constant" : "text",
      })),
    };
  };
  // Opens the list by itself right after "name: ", where there is one.
  let asked = false;
  const again = (view) =>
    setTimeout(() => {
      asked = true;
      startCompletion(view);
    }, 0);
  const place = (state) => {
    const text = state.doc.toString();
    const p = toPosition(state.doc, state.selection.main.head);
    const es = entries(text);
    return { es, here: at(es, text, p.line, p.character) };
  };
  const follow = EditorView.updateListener.of((u) => {
    if (u.docChanged) onChange?.(u.state.doc.toString());
    if (u.docChanged || u.selectionSet) onLook?.(place(u.state));
    if (u.transactions.some((tr) => tr.effects.some((e) => e.is(foldEffect) || e.is(unfoldEffect)))) onFold?.(remember(u.state));
    if (u.transactions.some((tr) => tr.isUserEvent("input.type"))) {
      const head = u.state.selection.main.head;
      const l = u.state.doc.lineAt(head);
      if (/^\s*(- )?[\w-]+: $/.test(u.state.sliceDoc(l.from, head)) && complete(schema, u.state.doc.toString(), l.number - 1, head - l.from, known?.())) again(u.view);
    }
  });
  const view = new EditorView({
    parent,
    state: EditorState.create({
      doc: text,
      extensions: [
        EditorView.lineWrapping,
        lineNumbers(),
        highlightActiveLineGutter(),
        foldGutter(),
        codeFolding({
          preparePlaceholder: (state, r) => state.doc.lineAt(r.to).number - state.doc.lineAt(r.from).number,
          placeholderDOM(_view, onclick, n) {
            const dom = document.createElement("span");
            dom.className = "cm-foldPlaceholder";
            dom.textContent = t("{n} lines", { n });
            dom.onclick = onclick;
            return dom;
          },
        }),
        lintGutter(),
        history(),
        drawSelection(),
        indentOnInput(),
        bracketMatching(),
        highlightActiveLine(),
        syntaxHighlighting(colours),
        yaml(),
        EditorState.tabSize.of(2),
        lint,
        hover,
        autocompletion({ override: [offer] }),
        keymap.of([...defaultKeymap, ...historyKeymap, ...foldKeymap, ...completionKeymap, indentWithTab]),
        follow,
        EditorView.theme({}, { dark: true }),
      ],
    }),
  });
  show(view, remembered);
  onLook?.(place(view.state));
  const lineStart = (e) => view.state.doc.line(e.line + 1).from + e.indent;
  return {
    view,
    text: () => view.state.doc.toString(),
    set(all) {
      const now = remember(view.state);
      view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: all } });
      show(view, now);
    },
    // go puts the cursor on a setting, and makes its place if there is none.
    go(path) {
      const { at, changes } = wayTo(view.state, path);
      view.dispatch({ changes: changes ?? undefined, selection: { anchor: at } });
      openAt(view, [view.state.doc.lineAt(at).to + 1, at]);
      view.dispatch({ effects: EditorView.scrollIntoView(at, { y: "center" }) });
      view.focus();
    },
    // visit is go for something that is there: nothing is written.
    visit(path) {
      const e = path.length ? find(entries(view.state.doc.toString()), path) : null;
      const at = e ? lineStart(e) : 0;
      view.dispatch({ selection: { anchor: at } });
      openAt(view, [at, view.state.doc.lineAt(at).to + 1]);
      view.dispatch({ effects: EditorView.scrollIntoView(at, { y: "start", yMargin: 40 }) });
      view.focus();
    },
    // add writes a setting's name at the end of its section, ready for a value.
    add(path, key) {
      const es = entries(view.state.doc.toString());
      const sect = path.length ? find(es, path) : null;
      const doc = view.state.doc;
      const kids = sect ? es.filter((e) => e.path.length === path.length + 1 && path.every((p, i) => e.path[i] === p)) : [];
      const indent = sect ? (kids[0]?.indent ?? sect.indent + 2) : 0;
      let from = doc.length;
      let lead = "\n";
      if (sect) from = doc.line(sect.end + 1).to;
      else {
        while (from > 0 && /\s/.test(doc.sliceString(from - 1, from))) from--;
        lead = from ? "\n\n" : "";
      }
      // "git: {}" or "git: []" has no room for a line below it.
      const empty = sect && !kids.length && /^(\{\s*\}|\[\s*\])$/.test(sect.value);
      const text = lead + " ".repeat(indent) + opening(key, rule(schema, [...path, key]), indent);
      const start = empty ? doc.line(sect.line + 1).from + doc.line(sect.line + 1).text.lastIndexOf(sect.value) : from;
      const inside = text.endsWith("[]") ? -1 : 0;
      view.dispatch({ changes: { from: start, to: from, insert: text }, selection: { anchor: start + text.length + inside }, userEvent: "input", scrollIntoView: true });
      openAt(view, [start + text.length]);
      view.focus();
      again(view);
    },
    foldAsAtFirst: () => show(view, null),
    unfoldAll: () => openAll(view),
    folds: () => remember(view.state),
    top: () => view.scrollDOM.scrollTop,
    scrollTo: (y) => requestAnimationFrame(() => (view.scrollDOM.scrollTop = y)),
    relint: () => forceLinting(view),
    destroy() {
      view.destroy();
      ls.close();
    },
  };
}
