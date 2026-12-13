import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// The page is static: `npm run build` writes dist/, which any file server,
// or `npx vite preview`, can serve.
export default defineConfig({
  plugins: [react()],
  base: "./",
  // ELK's bundled layout engine is most of the page; it loads once, locally.
  build: { chunkSizeWarningLimit: 2500 },
  server: { host: "127.0.0.1" },
  preview: { host: "127.0.0.1" },
});
