// The few pieces of Node's path module the YAML language service uses, for
// the browser. It only ever handles the one in-memory file and the schema URN.
const parts = (p) => String(p).split("/");
export const sep = "/";
export const basename = (p, ext) => {
  const b = parts(p).pop() ?? "";
  return ext && b.endsWith(ext) ? b.slice(0, -ext.length) : b;
};
export const extname = (p) => {
  const b = basename(p);
  const i = b.lastIndexOf(".");
  return i > 0 ? b.slice(i) : "";
};
export const isAbsolute = (p) => String(p).startsWith("/");
export const normalize = (p) => String(p).replace(/\/+/g, "/");
export const join = (...ps) => normalize(ps.filter(Boolean).join("/"));
export const resolve = (...ps) => {
  let out = "";
  for (const p of ps) out = isAbsolute(p) ? p : out + "/" + p;
  return normalize(out || "/");
};
export const dirname = (p) => parts(p).slice(0, -1).join("/") || "/";
export const parse = (p) => ({ root: isAbsolute(p) ? "/" : "", dir: dirname(p), base: basename(p), ext: extname(p), name: basename(p, extname(p)) });
export default { sep, basename, extname, isAbsolute, normalize, join, resolve, dirname, parse };
