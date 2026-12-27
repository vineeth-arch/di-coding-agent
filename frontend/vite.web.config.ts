import { resolve } from 'node:path'
import { defineConfig } from 'vite'
import { rendererConfig } from './vite.renderer'

const backend = `http://${process.env.DICODING_ADDR ?? '127.0.0.1:5399'}`

export default defineConfig(({ mode }) => ({
  root: resolve('src/renderer'),
  ...rendererConfig(mode),
  build: {
    outDir: resolve('dist-web'),
    emptyOutDir: true,
  },
  preview: { allowedHosts: ['.ts.net'] },
  server: {
    port: Number(process.env.WEB_RENDERER_PORT ?? 5181),
    strictPort: true,
    proxy: {
      '/health': backend,
      '/jazmem': backend,
      '/mcp': backend,
      '/v1': backend,
    },
  },
}))
