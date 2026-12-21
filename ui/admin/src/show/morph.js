// morph makes the nodes under `old` look like those under `fresh` and keeps
// every node that can stay. A panel that is refreshed every few seconds is
// read while it is refreshed: a node that is replaced takes the reader's
// selection with it, and an emptied panel loses its scroll position.
// What is marked data-keep is a live part with its own refresh; it stays.
export function morph(old, fresh) {
  const a = [...old.childNodes];
  const b = [...fresh.childNodes];
  b.forEach((n, i) => {
    const o = a[i];
    if (!o) return old.appendChild(n);
    if (o.nodeType !== n.nodeType || o.nodeName !== n.nodeName) return o.replaceWith(n);
    if (o.nodeType !== 1) {
      if (o.nodeValue !== n.nodeValue) o.nodeValue = n.nodeValue;
      return;
    }
    for (const k of o.getAttributeNames()) if (!n.hasAttribute(k)) o.removeAttribute(k);
    for (const k of n.getAttributeNames()) if (o.getAttribute(k) !== n.getAttribute(k)) o.setAttribute(k, n.getAttribute(k));
    o.onclick = n.onclick;
    if (!o.hasAttribute("data-keep")) morph(o, n);
  });
  for (const o of a.slice(b.length)) o.remove();
}
