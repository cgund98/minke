import { svelte } from '@sveltejs/vite-plugin-svelte'
import { svelteTesting } from '@testing-library/svelte/vite'
import { defineConfig } from 'vitest/config'
import tauri from './src-tauri/tauri.conf.json' with { type: 'json' }

export default defineConfig({
  plugins: [svelte({ compilerOptions: { runes: true } }), svelteTesting()],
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
