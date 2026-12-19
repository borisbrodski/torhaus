import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// The admin UI is served by torhaus-admin under /admin/, behind mTLS inside
// the installation, and reached from outside only through the edge.
export default defineConfig({
  base: "/admin/",
  plugins: [react()],
  // Two pages: the engineer's view, and the show view for people who are not
  // engineers. The second shares no code with the first.
  build: { outDir: "dist", emptyOutDir: true, sourcemap: false, rollupOptions: { input: { main: "index.html", show: "show.html" } } },
  server: { port: 5173 },
});
