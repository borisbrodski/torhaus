// What Torhaus adds to Forgejo's pages: commits that wait for a review are
// marked in the graph, a click on a commit shows it beside the graph, and the
// trusted model summarises a commit or a whole push when asked.
//
// Everything shown here was written by an agent or a model. It is put on the
// page as text, never as HTML.
(() => {
  const ADMIN = "/admin/api/reviews";
  const base = window.config?.appSubUrl ?? "/git";
  const path = location.pathname.slice(base.length);
  const [, owner, repo, kind, arg] = path.split("/");
  if (owner !== "torhaus" || !repo) return;

  const el = (tag, cls, ...kids) => {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    e.append(...kids);
    return e;
  };
  const style = el("style");
  // On a phone Forgejo cuts the path of a file short, or leaves it out. There it
  // gets a line of its own, whole; and the list of files stands above the
  // changes where there is no room beside them. Editing a file here would make a
  // commit that no rule has checked and that never goes out, so that button goes.
  style.textContent = `
    .merge-section .update-button { display: none !important; }
    .diff-file-header-actions a[href*="/_edit/"] { display: none !important; }
    @media (max-width: 1000px), (max-height: 500px) {
      .diff-file-header { gap: 2px 8px; padding: 4px 8px !important; justify-content: flex-start !important; }
      .diff-file-header .diff-file-name { display: contents !important; }
      .diff-file-header .fold-file { order: 0; }
      .diff-file-header .file { order: 1; flex: 1 1 calc(100% - 48px) !important; min-width: 0; display: block !important; }
      .diff-file-header .file .file-link { display: inline !important; max-width: none !important; overflow: visible !important; white-space: normal !important; overflow-wrap: anywhere; -webkit-line-clamp: none !important; font-size: 13px; line-height: 1.35; }
      .diff-file-header .file > span { display: none !important; }
      .diff-file-header .file > button { padding: 0 6px !important; }
      .diff-file-header .diff-file-name > div { order: 2; margin-left: 28px; font-size: 13px; }
      .diff-file-header .diff-file-header-actions { order: 3; margin-left: auto; }
      .diff-file-header .unescape-button { display: none !important; }
      #diff-file-tree .item-file, #diff-file-tree .item-directory { height: auto !important; align-items: flex-start !important; padding-top: 3px; padding-bottom: 3px; }
      #diff-file-tree .item-file > svg, #diff-file-tree .item-directory > svg { flex: none; margin-top: 2px; }
      #diff-file-tree .gt-ellipsis { white-space: normal !important; overflow: visible !important; overflow-wrap: anywhere; font-size: 13px; line-height: 1.3; }
      #diff-file-tree .sub-items { margin-left: 8px !important; padding-left: 4px !important; }
    }
    @media (min-width: 768px) and (max-width: 1000px) {
      #diff-file-tree { flex: 0 0 250px !important; width: 250px !important; }
    }
    @media (max-width: 767px) {
      #diff-container { display: block !important; }
      #diff-file-tree { display: block !important; position: static !important; width: auto !important; height: auto !important; max-height: 34vh; overflow: auto; margin: 8px 0 12px; padding: 4px; border: 1px solid var(--color-secondary, #ccc); border-radius: 6px; }
      #diff-container #diff-content-container { width: 100%; }
      .code-diff .lines-num { width: 30px !important; min-width: 0 !important; padding: 0 4px !important; font-size: 11px; }
      .code-diff-unified col:nth-child(1), .code-diff-unified col:nth-child(2) { width: 34px !important; }
    }
    .th-wait { color: #b45309; border: 1px solid #b45309; border-radius: 4px; padding: 0 5px; font-size: 10px; line-height: 15px; margin-right: 6px; white-space: nowrap; }
    #rev-list li { cursor: pointer; }
    #rev-list li.th-on { background: var(--color-active, #0001); }
    .th-split .ui.container { width: auto !important; margin: 0 12px !important; }
    .th-split #git-graph-container { width: 46vw; }
    .th-preview { position: fixed; right: 0; top: 0; bottom: 0; width: 52vw; display: flex; flex-direction: column; background: var(--color-body, #fff); border-left: 1px solid var(--color-secondary, #ccc); z-index: 50; }
    .th-preview header { display: flex; gap: 8px; align-items: center; padding: 6px 12px; border-bottom: 1px solid var(--color-secondary, #ccc); }
    .th-preview header span { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-weight: 600; }
    .th-preview iframe { flex: 1; border: 0; width: 100%; }
    .th-sum { margin: 10px 0; padding: 12px 16px; border: 1px solid var(--color-secondary, #ccc); border-left: 4px solid #0d9488; border-radius: 6px; background: var(--color-box-body, #fafafa); }
    .th-sum small { color: var(--color-text-light-2, #777); }
    .th-sum p, .th-sum ul { margin: 6px 0; }
    .th-embedded #navbar, .th-embedded .page-footer, .th-embedded .secondary-nav, .th-embedded footer { display: none !important; }
    .th-embedded .ui.container { width: auto !important; margin: 0 10px !important; }`;
  document.head.append(style);

  // Bold, code and bullets; anything else stays the text it is.
  const words = (line) =>
    line.split(/(\*\*[^*]+\*\*|`[^`]+`|\*[^*]+\*)/).map((s) =>
      /^\*\*.+\*\*$/.test(s) ? el("b", "", s.slice(2, -2)) : /^`.+`$/.test(s) ? el("code", "", s.slice(1, -1)) : /^\*.+\*$/.test(s) ? el("i", "", s.slice(1, -1)) : s,
    );
  const text = (md) => {
    const out = [];
    let list = null;
    for (const raw of md.split("\n")) {
      const l = raw.trim();
      const m = /^[-*•]\s+(.*)$/.exec(l);
      if (m) {
        if (!list) out.push((list = el("ul")));
        list.append(el("li", "", ...words(m[1])));
        continue;
      }
      list = null;
      if (l) out.push(el("p", "", ...words(l)));
    }
    return out;
  };

  // The button that asks the trusted model, and the box its answer goes into.
  const summariser = (query, label, place) => {
    const b = el("button", "ui tiny button", label);
    b.type = "button";
    b.addEventListener("click", async () => {
      b.disabled = true;
      const box = document.querySelector(".th-sum") ?? el("div", "th-sum");
      box.replaceChildren(el("small", "", "The trusted model reads …"));
      place(box);
      try {
        const r = await fetch(ADMIN + "/summary?" + query, { cache: "no-store" });
        const j = await r.json().catch(() => ({}));
        if (!r.ok) throw new Error(j.error ?? "HTTP " + r.status);
        box.replaceChildren(...text(j.summary), el("small", "", "Files and numbers come from git, the sentences from the trusted model: advice, not a check."));
      } catch (e) {
        box.replaceChildren(el("p", "", "No summary: " + e.message));
      }
      b.disabled = false;
    });
    return b;
  };

  const waiting = async () => {
    const r = await fetch(ADMIN, { cache: "no-store" });
    if (!r.ok) return [];
    return ((await r.json()).pushes ?? []).filter((p) => p.remote === repo && (p.status === "held" || p.status === "reviewing"));
  };

  const graph = async () => {
    const mark = (pushes) => {
      const wait = new Map(pushes.flatMap((p) => (p.commits ?? []).map((c) => [c.sha, p])));
      for (const li of document.querySelectorAll("#rev-list li")) {
        const p = wait.get(li.id.replace("commit-", ""));
        if (p && !li.querySelector(".th-wait")) li.querySelector(".message")?.before(Object.assign(el("span", "th-wait", "waits"), { title: "waits for your review" }));
      }
    };
    const list = await waiting().catch(() => []);
    mark(list);
    new MutationObserver(() => mark(list)).observe(document.querySelector("#git-graph-container") ?? document.body, { childList: true, subtree: true });

    let pane = null;
    const show = (li) => {
      if (!li) return;
      document.querySelector("#rev-list li.th-on")?.classList.remove("th-on");
      li.classList.add("th-on");
      li.scrollIntoView({ block: "nearest" });
      const href = li.querySelector("a.sha")?.getAttribute("href");
      if (!href) return;
      if (!pane) {
        const close = el("button", "ui tiny button", "close");
        const full = el("a", "ui tiny button", "open in full");
        pane = el("div", "th-preview", el("header", "", el("span"), full, close), el("iframe"));
        close.addEventListener("click", () => {
          pane.remove();
          pane = null;
          document.body.classList.remove("th-split");
        });
        document.body.append(pane);
        document.body.classList.add("th-split");
      }
      pane.querySelector("span").textContent = li.querySelector(".message")?.textContent.trim() ?? "";
      pane.querySelector("a").href = href;
      pane.querySelector("iframe").src = href + "?style=unified&torhaus=preview";
    };
    document.addEventListener("click", (e) => {
      const li = e.target.closest("#rev-list li");
      if (!li || e.ctrlKey || e.metaKey || e.button !== 0) return;
      const a = e.target.closest("a");
      if (a && !a.classList.contains("sha") && !a.closest(".message")) return; // branches and people keep their links
      e.preventDefault();
      show(li);
    });
    document.addEventListener("keydown", (e) => {
      const on = document.querySelector("#rev-list li.th-on");
      if (!on || (e.key !== "ArrowDown" && e.key !== "ArrowUp") || e.target.closest("input, textarea")) return;
      e.preventDefault();
      show(e.key === "ArrowDown" ? on.nextElementSibling : on.previousElementSibling);
    });
  };

  const commit = () => {
    if (new URLSearchParams(location.search).get("torhaus") === "preview") document.body.classList.add("th-embedded");
    const at = document.querySelector(".commit-header-buttons");
    const header = document.querySelector(".commit-header");
    const sha = /[0-9a-f]{40}/.exec(at?.querySelector("a")?.getAttribute("href") ?? "")?.[0] ?? arg;
    at?.prepend(summariser(new URLSearchParams({ remote: repo, sha }), "Summarise", (box) => header.after(box)));
  };

  const review = async () => {
    // Forgejo would offer a commit of its own here, one that no rule has
    // checked and that could not go out. The gateway does this itself.
    const update = document.querySelector(".merge-section .update-button");
    if (update) {
      update.closest(".item-section").replaceChildren(
        el("div", "", "The branch has moved upstream since. Torhaus puts these commits on top of it within a minute; reload the page then to merge. If they conflict, the agent is asked to solve it."),
      );
    }
    // The gateway keeps the commits on top of the branch, so what Forgejo calls
    // "Fast-forward only" is what others call this: no merge commit.
    const form = document.querySelector("#pull-request-merge-form");
    const rename = () => {
      const walk = document.createTreeWalker(form, NodeFilter.SHOW_TEXT);
      while (walk.nextNode()) if (walk.currentNode.data.trim() === "Fast-forward only") walk.currentNode.data = " Rebase and merge ";
    };
    if (form) {
      rename();
      new MutationObserver(rename).observe(form, { childList: true, subtree: true, characterData: true });
    }
    const meta = document.querySelector(".issue-title-meta");
    if (!meta) return;
    // The newest version of this review; the list has the newest first.
    const all = await fetch("/admin/api/reviews", { cache: "no-store" }).then((r) => (r.ok ? r.json() : {})).catch(() => ({}));
    const push = (all.pushes ?? []).find((p) => p.remote === repo && String(p.review_no) === arg);
    if (!push) return;
    meta.append(summariser(new URLSearchParams({ id: push.id }), "Summarise these commits", (box) => meta.after(box)));
  };

  if (kind === "graph") graph();
  if (kind === "commit") commit();
  if (kind === "pulls" && arg) review();
})();
