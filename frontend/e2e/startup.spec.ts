import { expect, test } from './test'

test('connects to the local API', async ({ page }) => {
  await page.goto('/')

  await expect(page.getByRole('img', { name: 'Minke' })).toBeVisible()
  await page.getByRole('button', { name: 'Settings' }).click()
  await expect(page.getByText('Connected to the local API, version e2e')).toBeVisible()
})

test('says why the API could not start, and tries again', async ({ page, shell }) => {
  await shell.failToStart()
  await page.goto('/')

  await expect(page.getByRole('alert')).toContainText(
    'The local API could not start: create log folder'
  )
  await page.getByRole('button', { name: 'Try again' }).click()

  await expect(page.getByRole('navigation', { name: 'Sessions' })).toBeVisible()
})

test.describe('after a crash', () => {
  // The browser logs that the event stream broke off.
  test.use({ expectedErrors: /Failed to load resource/ })

  test('notices when the API crashes, and starts it again', async ({ page, shell }) => {
    await page.goto('/')
    await expect(page.getByRole('navigation', { name: 'Sessions' })).toBeVisible()

    await shell.crashApi()

    await expect(page.getByRole('alert')).toContainText('The local API stopped.')
    await page.getByRole('button', { name: 'Try again' }).click()
    await expect(page.getByRole('navigation', { name: 'Sessions' })).toBeVisible()
  })
})
