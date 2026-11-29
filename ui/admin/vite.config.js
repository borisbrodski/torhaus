import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// The admin UI is served by torhaus-admin under /admin/, behind mTLS inside
// the installation, and reached from outside only through the edge.
export default defineConfig({
  base: "/admin/",
  plugins: [react()],
  build: { outDir: "dist", emptyOutDir: true, sourcemap: false },
  server: { port: 5173 },
});
