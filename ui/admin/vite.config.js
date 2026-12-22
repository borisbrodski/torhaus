import { defineConfig } from "vite";
import { fileURLToPath } from "node:url";
import react from "@vitejs/plugin-react";

// The admin UI is served by torhaus-admin under /admin/, behind mTLS inside
// the installation, and reached from outside only through the edge.
export default defineConfig({
  base: "/admin/",
  plugins: [react()],
  // The settings editor's YAML service imports prettier for formatting, which
  // the editor does not offer: a stub keeps a megabyte out of the page.
  resolve: { alias: [{ find: /^prettier\/(standalone|plugins\/yaml|plugins\/estree)$/, replacement: fileURLToPath(new URL("./src/settings/no-prettier.js", import.meta.url)) },
    // ...and its few uses of Node's path module get a small browser version.
    { find: /^path$/, replacement: fileURLToPath(new URL("./src/settings/path-lite.js", import.meta.url)) }] },
  // Two pages: the engineer's view, and the show view for people who are not
  // engineers. The second shares no code with the first.
  build: { outDir: "dist", emptyOutDir: true, sourcemap: false, rollupOptions: { input: { main: "index.html", show: "show.html" } } },
  server: { port: 5173 },
});
