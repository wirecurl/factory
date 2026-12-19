import path from "node:path"
import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { defineConfig } from "vite"

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: { alias: { "@": path.resolve(__dirname, "./src"), "@design": path.resolve(__dirname, "../design") } },
  build: { outDir: "../internal/server/ui/dist", emptyOutDir: true, chunkSizeWarningLimit: 4096 },
  // The design tokens live in ../design, outside this package.
  server: { proxy: { "/api": { target: "http://127.0.0.1:8080", ws: true } }, fs: { allow: [".."] } },
})
