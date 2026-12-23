import { defineConfig, devices } from '@playwright/test'
import { createServer, type AddressInfo } from 'node:net'

// A free port, so that several worktrees can run the tests at the same time.
// The workers load this file again and inherit the variable.
process.env.MINKE_E2E_PORT ??= String(await freePort())
const baseURL = `http://127.0.0.1:${process.env.MINKE_E2E_PORT}`

export default defineConfig({
  testDir: 'e2e',
  globalSetup: './e2e/build-api.ts',
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  // A test that passes only sometimes is a bug, so nothing is retried.
  retries: 0,
  reporter: [['list'], ['html', { open: 'never' }]],
  use: {
    baseURL,
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure'
  },
  // Minke ships in WKWebView on macOS, so WebKit is the engine that matters.
  projects: [
    {
      name: 'webkit',
      use: { ...devices['Desktop Safari'], viewport: { width: 1280, height: 820 } }
    }
  ],
  webServer: {
    command: `pnpm build && pnpm exec vite preview --host 127.0.0.1 --port ${process.env.MINKE_E2E_PORT} --strictPort`,
    url: baseURL,
    reuseExistingServer: false
  }
})

function freePort(): Promise<number> {
  return new Promise((resolve, reject) => {
    const server = createServer()
    server.on('error', reject)
    server.listen(0, '127.0.0.1', () => {
      const { port } = server.address() as AddressInfo
      server.close(() => resolve(port))
    })
  })
}
