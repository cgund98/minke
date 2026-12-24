import { strip } from './projects'
import { expect, test } from './test'

// These cover the screens on sample data, with the branches, worktrees, and sandboxes that the API
// does not have yet. projects.spec.ts beside this covers projects and sessions with the real API.

test('starts a session, and Claude replies', async ({ page }) => {
  await page.goto('/?sample')
  await page.getByRole('button', { name: 'New session', exact: true }).click()

  await page.getByRole('button', { name: /^Project:/ }).click()
  await page.getByRole('combobox', { name: 'Search projects' }).fill('minnow')
  await page.keyboard.press('Enter')
  await page.getByRole('combobox', { name: /^Sandbox:/ }).click()
  await page.getByRole('option', { name: 'VM' }).click()

  await page.getByRole('textbox', { name: 'Worktree name' }).fill('MIN 7')
  await page.keyboard.press('Enter')
  await page.keyboard.type('Add a --json flag')
  await page.keyboard.press('Enter')

  await expect(page.getByRole('heading', { name: 'MIN-7' })).toBeVisible()
  await expect(page.getByText('Setting up a VM')).toBeVisible()
  const chat = page.getByRole('main', { name: 'Conversation' })
  await expect(chat).toContainText('Add a --json flag')
  await expect(page.getByText('Working in a VM')).toBeVisible()
  await expect(chat).toContainText('This is a sample reply.')
  await expect(page.getByRole('textbox', { name: 'Message Claude' })).toBeFocused()
})

test('refuses a worktree name that is taken or not valid', async ({ page }) => {
  await page.goto('/?sample#/new/harbor-api')
  const name = page.getByRole('textbox', { name: 'Worktree name' })

  await page.getByRole('textbox', { name: 'Message Claude' }).fill('Go')
  await page.keyboard.press('Enter')
  await expect(page.getByText('Enter a worktree name to start.')).toBeVisible()
  await expect(name).toBeFocused()

  await name.fill('a/b')
  await page.keyboard.press('Enter')
  await expect(page.getByText('Use a name without slashes.')).toBeVisible()

  await name.fill('har-142')
  await expect(page.getByText('HAR-142 already exists in harbor-api.')).toBeVisible()
  await page.getByRole('button', { name: 'Open it' }).click()
  await expect(page.getByRole('heading', { name: 'HAR-142' })).toBeVisible()
})

test('opens a folder as a project, and offers the repository around a subfolder', async ({
  page
}) => {
  await page.goto('/?sample#/new')
  await page.getByRole('button', { name: 'Project: Choose a project' }).click()
  await page.getByRole('option', { name: 'Open Folder…' }).click()

  await page.getByRole('textbox', { name: 'Folder path' }).fill('~/Code/ledger-api/src')
  await page.keyboard.press('Enter')
  await expect(page.getByText('src is inside ledger-api.')).toBeVisible()
  await page.getByRole('button', { name: 'Open ledger-api' }).click()

  await expect(page.getByRole('button', { name: 'Project: ledger-api' })).toBeVisible()
  await expect(page.getByRole('dialog')).toBeHidden()
})

test('answers an approval, then stops Claude', async ({ page }) => {
  await page.goto('/?sample')
  await page.getByRole('button', { name: /^HAR-147/ }).click()
  await page.getByRole('button', { name: 'Allow once' }).click()

  await expect(page.getByText('You allowed once:')).toBeVisible()
  await page.getByRole('button', { name: 'Stop' }).click()
  await expect(page.getByText('You stopped Claude.')).toBeVisible()

  // The button above the message box opens Branch, where its own button does the step.
  await page.getByRole('button', { name: 'Commit', exact: true }).click()
  const sidebar = page.getByRole('complementary', { name: 'Sidebar' })
  await sidebar.getByRole('button', { name: 'Commit', exact: true }).click()
  await sidebar.getByRole('button', { name: 'Push', exact: true }).click()
  await sidebar.getByRole('button', { name: 'Create review' }).click()
  await expect(strip(page)).toContainText('Review #218 open, waiting for review')
})

test('attaches a picture and a file to a message', async ({ page }) => {
  await page.goto('/?sample#/sessions/harbor-api/HAR-142')
  await page.locator('input[type=file]').setInputFiles([
    {
      name: 'dot.png',
      mimeType: 'image/png',
      buffer: Buffer.from(
        'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==',
        'base64'
      )
    },
    { name: 'notes.txt', mimeType: 'text/plain', buffer: Buffer.from('hi') },
    { name: 'wrong.txt', mimeType: 'text/plain', buffer: Buffer.from('no') }
  ])
  await page.getByRole('button', { name: 'Remove wrong.txt' }).click()
  await page.getByRole('button', { name: 'Send message' }).click()

  const chat = page.getByRole('main', { name: 'Conversation' })
  await expect(chat.getByRole('img', { name: 'dot.png' })).toBeVisible()
  await expect(chat).toContainText('notes.txt')
  await expect(chat).not.toContainText('wrong.txt')
})

test('finds a session from the keyboard', async ({ page }) => {
  await page.goto('/?sample')
  await expect(page.getByRole('heading', { name: 'HAR-142' })).toBeVisible()

  await page.keyboard.press('Meta+k')
  await expect(page.getByRole('combobox', { name: 'Search sessions' })).toBeFocused()
  await page.keyboard.type('timeout')
  await expect(page.getByRole('option')).toHaveCount(1)
  await page.keyboard.press('Enter')
  await expect(page.getByRole('heading', { name: 'HAR-97' })).toBeVisible()

  await page.getByRole('button', { name: /^Older sessions/ }).click()
  const search = page.getByRole('combobox', { name: 'Search sessions in harbor-api' })
  await expect(search).toBeFocused()
  await expect(search).toHaveValue('')
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog')).toBeHidden()
})

test('renames, archives, and deletes a session', async ({ page }) => {
  await page.goto('/?sample#/sessions/tidepool-web/TID-58')
  const menu = page.getByRole('button', { name: 'Session actions' })

  await menu.click()
  await page.getByRole('menuitem', { name: 'Rename session' }).click()
  const name = page.getByRole('textbox', { name: 'Session name' })
  await expect(name).toBeFocused()
  await name.fill('TID-60')
  await expect(page.getByText('Already in use')).toBeVisible()
  await name.fill('Steady tables')
  await page.keyboard.press('Enter')
  await expect(page.getByRole('heading', { name: 'Steady tables' })).toBeVisible()

  await menu.click()
  await page.getByRole('menuitem', { name: 'Archive session' }).click()
  await expect(page.getByRole('button', { name: /^Steady tables/ })).toBeHidden()
  await expect(page.getByRole('heading', { name: 'TID-60' })).toBeVisible()

  await menu.click()
  await page.getByRole('menuitem', { name: 'Delete session…' }).click()
  await page
    .getByRole('alertdialog', { name: 'Delete TID-60?' })
    .getByRole('button', { name: 'Delete session' })
    .click()
  await expect(page.getByRole('heading', { name: 'reports-dark-theme' })).toBeVisible()
  await expect(page.getByRole('button', { name: /^TID-60/ })).toBeHidden()
})

test('each session keeps its own message and model', async ({ page }) => {
  await page.goto('/?sample')
  await page.getByRole('textbox', { name: 'Message Claude' }).fill('Half a thought')
  await page.getByRole('button', { name: /^Model:/ }).click()
  await page.getByRole('menuitem', { name: /^Effort/ }).click()
  await page.getByRole('menuitemradio', { name: 'Max' }).click()
  await expect(page.getByRole('button', { name: 'Model: Opus 5.6, effort: Max' })).toBeVisible()

  await page.getByRole('button', { name: /^HAR-138/ }).click()
  await expect(page.getByRole('textbox', { name: 'Message Claude' })).toHaveValue('')
  await expect(page.getByRole('button', { name: 'Model: Opus 5.6, effort: Medium' })).toBeVisible()

  await page.getByRole('button', { name: /^HAR-142/ }).click()
  await expect(page.getByRole('textbox', { name: 'Message Claude' })).toHaveValue('Half a thought')
})

test('settings open over the session, and Escape closes them', async ({ page }) => {
  await page.goto('/?sample#/sessions/harbor-api/HAR-138')
  await page.getByRole('button', { name: 'Settings' }).click()

  const settings = page.getByRole('dialog', { name: 'Settings' })
  await settings.getByRole('tab', { name: 'harbor-api' }).click()
  await expect(settings.getByRole('tabpanel', { name: 'harbor-api' })).toContainText(
    'Setup commands'
  )

  await page.keyboard.press('Escape')
  await expect(settings).toBeHidden()
  await expect(page.getByRole('heading', { name: 'HAR-138' })).toBeVisible()
})

test('changes the colors, and keeps them after a reload', async ({ page }) => {
  await page.goto('/?sample#/settings')
  const colors = page.getByRole('combobox', { name: /^Colors:/ })
  await expect(colors).toHaveAccessibleName('Colors: Umber')
  await expect(page.locator('body')).toHaveCSS('background-color', 'rgb(20, 18, 16)')

  await colors.click()
  await page.getByRole('option', { name: 'Fog' }).click()
  await expect(page.locator('body')).toHaveCSS('background-color', 'rgb(247, 251, 254)')

  await page.reload()
  await expect(colors).toHaveAccessibleName('Colors: Fog')
  await expect(page.locator('body')).toHaveCSS('background-color', 'rgb(247, 251, 254)')
})
