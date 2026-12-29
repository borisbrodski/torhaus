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
import { autocompletion, completionKeymap } from "@codemirror/autocomplete";
import { mdNodes } from "../show/md.js";
import { closeSections, openSectionsAt, wayTo } from "./fold.js";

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
export function createEditor(parent, { text, schema, onChange, serverProblems }) {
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
      if (view.state.doc === doc) openSectionsAt(view, out.filter((d) => d.severity === "error").map((d) => d.from));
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
  const complete = async (ctx) => {
    const word = ctx.matchBefore(/[\w.-]*/);
    const res = await ls.ask("complete", { text: ctx.state.doc.toString(), position: toPosition(ctx.state.doc, ctx.pos) }).catch(() => null);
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
  const view = new EditorView({
    parent,
    state: EditorState.create({
      doc: text,
      extensions: [
        EditorView.lineWrapping,
        lineNumbers(),
        highlightActiveLineGutter(),
        foldGutter(),
        codeFolding(),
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
        autocompletion({ override: [complete] }),
        keymap.of([...defaultKeymap, ...historyKeymap, ...foldKeymap, ...completionKeymap, indentWithTab]),
        EditorView.updateListener.of((u) => u.docChanged && onChange?.(u.state.doc.toString())),
        EditorView.theme({}, { dark: true }),
      ],
    }),
  });
  closeSections(view);
  return {
    view,
    text: () => view.state.doc.toString(),
    set(t) {
      view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: t } });
      closeSections(view);
    },
    // go puts the cursor on a setting, and makes its place if there is none.
    go(path) {
      const { at, changes } = wayTo(view.state, path);
      view.dispatch({ changes: changes ?? undefined, selection: { anchor: at } });
      openSectionsAt(view, [view.state.doc.lineAt(at).to + 1, at]);
      view.dispatch({ effects: EditorView.scrollIntoView(at, { y: "center" }) });
      view.focus();
    },
    relint: () => forceLinting(view),
    destroy() {
      view.destroy();
      ls.close();
    },
  };
}
