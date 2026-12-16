import { defineConfig } from 'vitest/config'
import vue from '@vitejs/plugin-vue'
import { writeFile } from 'node:fs/promises'
import { join } from 'node:path'

export default defineConfig({
  plugins: [
    vue(),
    {
      name: 'wails-embed-placeholder',
      async writeBundle(output) {
        if (output.dir) await writeFile(join(output.dir, '.gitkeep'), '')
      },
    },
  ],
  test: { include: ['tests/**/*.test.ts'] },
})
