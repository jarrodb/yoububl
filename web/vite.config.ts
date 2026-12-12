import react from '@vitejs/plugin-react'
import { readFile } from 'node:fs/promises'
import type { Plugin } from 'vite'
import { defineConfig } from 'vitest/config'

// In the image, nginx serves /config.json, written by the entrypoint from
// YOUBUBL_AUTH_* env. The dev server serves config.local.json (the kind
// cluster's values) at that path.
function localConfig(): Plugin {
  return {
    name: 'yoububl-local-config',
    apply: 'serve',
    configureServer(server) {
      server.middlewares.use('/config.json', (_req, res) => {
        readFile(new URL('./config.local.json', import.meta.url), 'utf8')
          .then((body) => {
            res.setHeader('Content-Type', 'application/json')
            res.setHeader('Cache-Control', 'no-store')
            res.end(body)
          })
          .catch((err: unknown) => {
            res.statusCode = 500
            res.end(String(err))
          })
      })
    },
  }
}

export default defineConfig({
  plugins: [react(), localConfig()],
  // The app calls the API on its own origin under /api; the dev server passes
  // that to the kind cluster's app host. The dev CA is not in Node's trust
  // store, so verification is off for this dev-only proxy.
  server: {
    proxy: {
      '/api': {
        target: process.env.YOUBUBL_WEB_URL ?? 'https://yoububl.test',
        changeOrigin: true,
        secure: false,
      },
    },
  },
  // Module workers in the build as in the dev server (render.worker.ts).
  worker: { format: 'es' },
  build: {
    target: 'es2022',
    sourcemap: false,
  },
  test: {
    environment: 'jsdom',
    include: ['src/**/*.test.{ts,tsx}'],
    setupFiles: ['./src/test/setup.ts'],
    restoreMocks: true,
  },
})
