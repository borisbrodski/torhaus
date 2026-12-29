// The address of a search, from what the human set. Times are typed in the
// browser's own zone and sent in UTC.
export function address(base, { text, origins, levels, from, to }, page = {}) {
  const q = new URLSearchParams();
  if (text?.trim()) q.set("q", text.trim());
  for (const o of origins ?? []) q.append("origin", o);
  for (const l of levels ?? []) q.append("level", l);
  for (const [k, v] of [["from", from], ["to", to]]) {
    const at = v ? new Date(v) : null;
    if (at && !isNaN(at)) q.set(k, at.toISOString().replace(/\.\d+Z$/, "Z"));
  }
  for (const [k, v] of Object.entries(page)) if (v) q.set(k, String(v));
  const s = q.toString();
  return s ? `${base}?${s}` : base;
}

// toggled puts a value into a list or takes it out.
export const toggled = (list, v) => (list.includes(v) ? list.filter((x) => x !== v) : [...list, v]);
