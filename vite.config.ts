import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { resolve } from "node:path"
import { defineConfig } from "vite"

// Used by the shadcn CLI and optional browser-only UI development.
export default defineConfig({
  root: resolve("src/renderer"),
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: {
      "@": resolve("src/renderer"),
    },
  },
})
