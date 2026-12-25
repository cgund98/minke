import { svelte } from '@sveltejs/vite-plugin-svelte'
import { svelteTesting } from '@testing-library/svelte/vite'
import type { Plugin } from 'vite'
import { defineConfig } from 'vitest/config'
import tauri from './src-tauri/tauri.conf.json' with { type: 'json' }

/**
 * A grammar must not import the file that the worker starts from. In the packaged app, that runs the
 * worker a second time, and TypeScript and Svelte have no colors. The end-to-end tests cannot see
 * it, because their browser does not do that. See src/features/sidebar/coloring-worker.ts.
 */
const workerRunsOnce: Plugin = {
  name: 'worker-runs-once',
  generateBundle(_, bundle) {
    const chunks = Object.values(bundle).filter((file) => file.type === 'chunk')
    const entries = new Set(chunks.filter(({ isEntry }) => isEntry).map(({ fileName }) => fileName))
    for (const { fileName, imports, dynamicImports } of chunks) {
      const entry = [...imports, ...dynamicImports].find((file) => entries.has(file))
      if (entry) this.error(`${fileName} imports ${entry}, which starts a worker`)
    }
  }
}

export default defineConfig({
  plugins: [svelte({ compilerOptions: { runes: true } }), svelteTesting()],
  worker: { format: 'es', plugins: () => [workerRunsOnce] },
  // Vite does not look into workers before they start. It would find these then, and reload the page.
  optimizeDeps: {
    include: ['shiki/core', 'shiki/engine/javascript'],
    exclude: ['@shikijs/langs']
  },
  // Grammars are large, and are only loaded when they are needed. That of C++ is 800 kB.
  build: { chunkSizeWarningLimit: 900 },
  // Keep Rust errors on screen during `tauri dev`.
  clearScreen: false,
  server: {
    // Tauri and the API's allowed origin both name this port.
    port: 1440,
    strictPort: true,
    // For a browser. In the desktop app the UI calls the sidecar directly.
    proxy: {
      '/api': { target: process.env.MINKE_API ?? 'http://127.0.0.1:1441', changeOrigin: true }
    },
    watch: { ignored: ['**/src-tauri/**'] }
  },
  preview: {
    // The end-to-end tests run under the packaged app's content security policy.
    headers: { 'Content-Security-Policy': tauri.app.security.csp }
  },
  test: {
    environment: 'happy-dom',
    include: ['src/**/*.test.ts', 'app-cli/**/*.test.ts']
  }
})
