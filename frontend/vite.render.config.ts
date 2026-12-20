import { defineConfig } from 'vite'
import { fileURLToPath } from 'node:url'

export default defineConfig({
  base: './',
  root: fileURLToPath(new URL('./render/', import.meta.url)),
  build: {
    outDir: fileURLToPath(new URL('./dist/render/', import.meta.url)),
    emptyOutDir: true,
    target: 'es2023',
  },
})
