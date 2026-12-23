import { test as base } from '@playwright/test'
import { Shell } from './shell'

export { expect } from '@playwright/test'

/**
 * Import `test` from here, not from @playwright/test. Each test gets an API of
 * its own, already starting, and fails when the page logs an error.
 */
export const test = base.extend<{ shell: Shell; noPageErrors: void }>({
  shell: [
    async ({ page, baseURL }, use, testInfo) => {
      const shell = await Shell.open(page, new URL(baseURL!).origin)
      shell.start()
      await use(shell)
      if (testInfo.status !== testInfo.expectedStatus) {
        await testInfo.attach('minke-api.log', { body: shell.log, contentType: 'text/plain' })
      }
      await shell.close()
    },
    { auto: true }
  ],
  noPageErrors: [
    async ({ page }, use) => {
      const errors: string[] = []
      page.on('pageerror', (error) => errors.push(String(error)))
      page.on('console', (message) => {
        if (message.type() === 'error') errors.push(message.text())
      })
      await use()
      if (errors.length > 0) throw new Error(`The page logged errors:\n${errors.join('\n')}`)
    },
    { auto: true }
  ]
})
