import type { Page } from '@playwright/test'
import { expect, test } from './test'

// The windows exist only with sample data for now, so these cover the screens and not the API.

const sidebar = (page: Page) => page.getByRole('complementary', { name: 'Sidebar' })
const strip = (page: Page) => page.getByRole('contentinfo')

async function openWindow(page: Page, name: string) {
  await sidebar(page).getByRole('button', { name: 'Open a window' }).click()
  await page.getByRole('menuitem', { name }).click()
  await expect(page.getByRole('tab', { name })).toBeFocused()
}

test('sends feedback to Claude, then squashes and force pushes from the keyboard', async ({
  page
}) => {
  await page.goto('/?sample#/sessions/harbor-api/HAR-138')
  await strip(page).getByRole('button', { name: 'View feedback' }).click()
  await sidebar(page)
    .getByRole('checkbox', { name: /page size/ })
    .uncheck()
  await sidebar(page).getByRole('button', { name: 'Send 1 to Claude' }).click()

  const chat = page.getByRole('main', { name: 'Conversation' })
  await expect(
    chat.getByRole('region', { name: 'Address this feedback on review #214' })
  ).toBeVisible()
  await expect(chat).toContainText('25 tests pass.', { timeout: 10_000 })

  await strip(page).getByRole('button', { name: 'Commit', exact: true }).focus()
  await page.keyboard.press('Enter')
  await expect(sidebar(page).getByText('Makes 1 commit and replaces')).toBeVisible()
  await expect(sidebar(page).getByRole('button', { name: 'Squash and force push' })).toBeFocused()
  await page.keyboard.press('Enter')

  await expect(sidebar(page).getByRole('button', { name: /^Review #214/ })).toBeVisible()
  await expect(
    sidebar(page).getByRole('list', { name: 'Commits on origin' }).getByRole('button')
  ).toHaveCount(1)
  // The other comment still waits.
  await expect(strip(page)).toContainText('1 new comment on review #214')
})

test("a refused push keeps the other person's commit", async ({ page }) => {
  await page.goto('/?sample#/sessions/tidepool-web/TID-56')
  await strip(page).getByRole('button', { name: 'Commit', exact: true }).click()
  await sidebar(page).getByRole('button', { name: 'Squash and force push' }).click()

  await expect(sidebar(page).getByText('Bring it in to keep both.')).toBeVisible()
  await expect(sidebar(page).getByText('Pushed by priya-n, not in your copy yet')).toBeVisible()
  await sidebar(page).getByRole('button', { name: 'Bring it in' }).click()
  await sidebar(page).getByRole('button', { name: 'Force push', exact: true }).click()

  await expect(sidebar(page).getByText("priya-n's commit", { exact: true })).toBeVisible()
  await expect(sidebar(page).getByText('replaced by the next push')).toHaveCount(0)
})

test('a hook stops a commit, and a squash can be undone', async ({ page }) => {
  await page.goto('/?sample#/sessions/tidepool-web/TID-55')
  await strip(page).getByRole('button', { name: 'Commit', exact: true }).click()
  const subject = sidebar(page).getByRole('textbox', { name: 'Commit message' })
  await expect(subject).toBeFocused()
  await subject.fill('Remember hidden columns')
  await subject.press('Enter')
  await expect(sidebar(page).getByRole('alert')).toContainText('Unexpected console statement')
  await sidebar(page).getByRole('button', { name: 'Commit without the hook' }).click()
  await expect(
    sidebar(page).getByRole('button', { name: /^Remember hidden columns/ })
  ).toBeVisible()

  await page.goto('/?sample#/sessions/tidepool-web/TID-57')
  await strip(page).getByRole('button', { name: 'Push', exact: true }).click()
  const commits = sidebar(page).getByRole('list', { name: 'Commits to push' })
  await commits
    .getByRole('button', { name: /^TID-57: Load/ })
    .dragTo(commits.getByRole('button', { name: /^TID-57: Test/ }))
  await expect(commits.getByRole('button', { name: /^TID-57:/ })).toHaveCount(1)
  await commits.getByRole('button', { name: 'Undo squash' }).click()
  await expect(commits.getByRole('button', { name: /^TID-57:/ })).toHaveCount(3)
})

test('reads changes and files, and follows links between them', async ({ page }) => {
  await page.goto('/?sample#/sessions/harbor-api/HAR-142')
  await page.getByRole('button', { name: 'Show sidebar' }).click()
  await sidebar(page)
    .getByRole('button', { name: /^Changes/ })
    .click()
  await sidebar(page).getByRole('button', { name: 'Fill the window' }).click()
  await sidebar(page)
    .getByRole('navigation', { name: 'Changed files' })
    .getByRole('button', { name: /^0042_delivery_attempts/ })
    .click()
  const diff = page.getByRole('region', { name: 'Diff' })
  await expect(diff.getByText('create table delivery_attempts (')).toBeInViewport()

  await sidebar(page).getByRole('combobox', { name: 'Show: All changes' }).click()
  await page.getByRole('option', { name: /^Uncommitted/ }).click()
  await expect(sidebar(page).getByRole('combobox', { name: 'Show: Uncommitted' })).toBeVisible()

  await openWindow(page, 'Files')
  await sidebar(page).getByRole('button', { name: 'webhooks.md' }).click()
  await expect(sidebar(page).getByRole('heading', { name: 'Signature' })).toBeVisible()
  await sidebar(page).getByRole('radio', { name: 'Source' }).click()
  await expect(sidebar(page).getByText('## Signature')).toBeVisible()
  await sidebar(page).getByRole('radio', { name: 'Rendered' }).click()
  await sidebar(page).getByRole('link', { name: 'deliver.ts' }).click()

  await sidebar(page)
    .getByRole('button', { name: /^Change 1 of/ })
    .click()
  await expect(sidebar(page).getByText('import { logger } from "../logger";')).toBeVisible()
})

test('arranges windows from the keyboard, and each session keeps its own', async ({ page }) => {
  await page.goto('/?sample#/sessions/harbor-api/HAR-142')
  await page.getByRole('button', { name: 'Show sidebar' }).click()
  await sidebar(page)
    .getByRole('button', { name: /^Changes/ })
    .click()
  await openWindow(page, 'Files')
  await openWindow(page, 'Terminal')

  await page.keyboard.press('Alt+ArrowLeft')
  await expect(page.getByRole('tab')).toHaveText(['Changes', 'Terminal 1', 'Files'])
  await page.keyboard.press('Home')
  await expect(page.getByRole('tab', { name: 'Changes' })).toBeFocused()
  await page.keyboard.press('Delete')
  await expect(page.getByRole('tab')).toHaveText(['Terminal 1', 'Files'])

  await sidebar(page).getByRole('button', { name: 'Move Terminal 1 below' }).click()
  const below = page.getByRole('tablist', { name: 'Windows below' })
  await expect(below.getByRole('tab', { name: 'Terminal' })).toBeFocused()

  await page.getByRole('button', { name: /^HAR-138/ }).click()
  await expect(sidebar(page)).toBeHidden()
  await page.getByRole('button', { name: /^HAR-142/ }).click()
  await expect(below.getByRole('tab', { name: 'Terminal' })).toBeVisible()

  await sidebar(page).getByRole('button', { name: 'Hide sidebar' }).click()
  await expect(page.getByRole('button', { name: 'Show sidebar' })).toBeFocused()
})

test('closing the last tab closes the sidebar, also when it fills the window', async ({ page }) => {
  await page.goto('/?sample#/sessions/harbor-api/HAR-142')
  const show = page.getByRole('button', { name: 'Show sidebar' })
  await show.click()
  await sidebar(page)
    .getByRole('button', { name: /^Changes/ })
    .click()
  await openWindow(page, 'Files')
  await sidebar(page).getByRole('button', { name: 'Fill the window' }).click()

  await page.getByRole('tab', { name: 'Files' }).press('Delete')
  await expect(page.getByRole('tab', { name: 'Changes' })).toBeFocused()
  await page.keyboard.press('Delete')
  await expect(sidebar(page)).toBeHidden()
  await expect(page.getByRole('main', { name: 'Conversation' })).toBeVisible()
  await expect(show).toBeFocused()

  // It opens again with the windows to choose from, beside the chat.
  await show.click()
  await expect(sidebar(page).getByRole('button', { name: /^Changes/ })).toBeVisible()
  await expect(sidebar(page).getByRole('button', { name: 'Fill the window' })).toBeVisible()
})

test('drags a tab to the lower half, and resizes the sidebar', async ({ page }) => {
  await page.goto('/?sample#/sessions/harbor-api/HAR-142')
  await page.getByRole('button', { name: 'Show sidebar' }).click()
  await sidebar(page)
    .getByRole('button', { name: /^Changes/ })
    .click()
  await openWindow(page, 'Files')
  const panel = page.getByRole('tabpanel')
  const { height } = (await panel.boundingBox())!
  await page
    .getByRole('tab', { name: 'Changes' })
    .dragTo(panel, { targetPosition: { x: 100, y: height - 60 } })
  await expect(
    page.getByRole('tablist', { name: 'Windows below' }).getByRole('tab', { name: 'Changes' })
  ).toBeVisible()

  const edge = page.getByRole('separator', { name: 'Sidebar width' })
  await expect(edge).toHaveAttribute('aria-valuenow', '480')
  await edge.press('ArrowRight')
  await expect(edge).toHaveAttribute('aria-valuenow', '456')

  await sidebar(page).getByRole('button', { name: 'Fill the window' }).click()
  await expect(page.getByRole('main', { name: 'Conversation' })).toBeHidden()
  await sidebar(page).getByRole('button', { name: 'Shrink' }).click()
  await expect(page.getByRole('main', { name: 'Conversation' })).toBeVisible()
})

test('stops a container that Claude works in, and starts it again', async ({ page }) => {
  await page.goto('/?sample#/sessions/harbor-api/HAR-151')
  await page.getByRole('button', { name: 'VM', exact: true }).click()
  await sidebar(page).getByRole('button', { name: 'Stop', exact: true }).click()
  await page
    .getByRole('alertdialog', { name: 'Stop the VM?' })
    .getByRole('button', { name: 'Stop' })
    .click()
  await expect(page.getByText('You stopped Claude.')).toBeVisible()
  await expect(page.getByRole('button', { name: 'VM stopped' })).toBeVisible()

  await openWindow(page, 'Terminal')
  await expect(sidebar(page).getByText('The VM is not running.')).toBeVisible()
  await page.getByRole('tab', { name: 'Environment' }).click()
  await sidebar(page).getByRole('button', { name: 'Start', exact: true }).click()
  await expect(sidebar(page).getByRole('status')).toHaveText('Running in a VM')

  await page.getByRole('tab', { name: 'Terminal' }).click()
  const command = sidebar(page).getByRole('textbox', { name: 'Command to run in the VM' })
  await command.fill('ls')
  await command.press('Enter')
  await expect(sidebar(page).getByRole('log')).toContainText('Commands do not run yet.')
  await expect(command).toHaveValue('')
})

test('edits the message of a commit, and pushes from the chat', async ({ page }) => {
  await page.goto('/?sample#/sessions/harbor-api/HAR-131')
  await page.getByRole('button', { name: 'Show sidebar' }).click()
  await sidebar(page)
    .getByRole('button', { name: /^Branch/ })
    .click()
  await sidebar(page)
    .getByRole('button', { name: /^HAR-131:/ })
    .click()
  await sidebar(page).getByRole('button', { name: 'Edit message' }).click()
  const subject = sidebar(page).getByRole('textbox', { name: 'Message of this commit' })
  await expect(subject).toBeFocused()
  await subject.fill('A better message')
  await subject.press('Enter')
  await expect(sidebar(page).getByText('On origin, replaced by the next push')).toBeVisible()

  // Nothing is left to decide, so this one does not wait for Branch.
  await expect(strip(page)).toContainText('1 commit, replacing 1 on origin')
  await strip(page).getByRole('button', { name: 'Force push' }).click()
  await expect(page.getByRole('textbox', { name: /^Message/ })).toBeFocused()
  await expect(sidebar(page).getByText('replaced by the next push')).toHaveCount(0)
  await expect(sidebar(page).getByRole('button', { name: 'A better message' })).toBeVisible()
})
