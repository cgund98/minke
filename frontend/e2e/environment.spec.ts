import { rm } from 'node:fs/promises'
import { chat, expect, openProject, startedWith, startSession, test } from './projects'

// The sandbox of a real session. Without Docker, that is the one that restricts nothing.

test('the environment says where Claude works, and stops and starts it', async ({
  page,
  shell,
  repository
}) => {
  await startedWith(page, shell, repository, 'say hello')
  await page.getByRole('button', { name: 'This computer' }).click()

  const status = page.getByRole('status').filter({ hasText: /this computer|Sandbox/ })
  await expect(status).toContainText('Running on this computer')
  await page.getByRole('button', { name: /What it can reach/ }).click()
  await expect(page.getByText('because this session has no container')).toBeVisible()
  await expect(page.getByText('You can move this session to one')).toBeVisible()

  const folder = `${repository}/.minke/worktrees/first`
  const path = page.getByTitle(folder, { exact: true })
  const openIn = page.getByRole('button', { name: 'Open in' })
  // The path is too long for the sidebar. It is cut off, and stays on the line of the button.
  expect(await path.evaluate((code) => code.scrollWidth > code.clientWidth)).toBe(true)
  const [text, button] = [(await path.boundingBox())!, (await openIn.boundingBox())!]
  expect(text.height).toBeLessThan(button.height)
  expect(text.x + text.width).toBeLessThan(button.x)
  expect(text.y).toBeGreaterThanOrEqual(button.y)

  await openIn.click()
  await page.getByRole('menuitem', { name: 'Zed' }).click()
  await expect.poll(() => shell.opened).toEqual([{ app: 'zed', folder }])

  await page.getByRole('button', { name: 'Stop', exact: true }).click()
  await expect(status).toContainText('Sandbox stopped')
  const row = page
    .getByRole('navigation', { name: 'Sessions' })
    .getByRole('button', { name: /^first/ })
  await expect(row).toContainText('Stopped')
  await page.getByRole('button', { name: 'Start', exact: true }).click()
  await expect(status).toContainText('Running on this computer')
  await expect(row).not.toContainText('Stopped')
})

test('a session gets the sandbox that was chosen for it, and can change it', async ({
  page,
  shell,
  repository
}) => {
  await rm(shell.sandboxDefaults) // Minke's own are a container, and no Docker answers here.
  await page.goto('/')
  await openProject(page, shell, repository)
  const sandbox = page.getByRole('combobox', { name: /^Sandbox:/ })
  await expect(sandbox).toHaveText('Container')
  await sandbox.click()
  await expect(page.getByRole('option', { name: 'MicroVM' })).toHaveAttribute(
    'aria-disabled',
    'true'
  )
  await page.getByRole('option', { name: 'Host' }).click()
  await expect(page.getByText('It can reach all of your files.')).toBeVisible()
  await startSession(page, 'first', 'say hello')
  await expect(chat(page)).toContainText('hello')
  await page.getByRole('button', { name: 'This computer', exact: true }).click()
  await expect(
    page.getByRole('status').filter({ hasText: 'Running on this computer' })
  ).toBeVisible()

  // What the project says still counts for the next one, which waits for Docker.
  await page
    .getByRole('button', { name: /^New session/ })
    .first()
    .click()
  await expect(sandbox).toHaveText('Container')
  await startSession(page, 'second', 'say moved')
  await page
    .getByRole('button', { name: /^Container/ })
    .first()
    .click()
  await expect(page.getByRole('status').filter({ hasText: 'Docker does not answer' })).toBeVisible()
  await page.getByRole('button', { name: 'Change sandbox' }).click()
  await expect(page.getByRole('menuitem', { name: /^MicroVM/ })).toHaveAttribute(
    'aria-disabled',
    'true'
  )
  await page.getByRole('menuitem', { name: 'Host', exact: true }).click()
  await page
    .getByRole('alertdialog', { name: 'Move this session out of its sandbox?' })
    .getByRole('button', { name: 'Move' })
    .click()
  await expect(
    page.getByRole('status').filter({ hasText: 'Running on this computer' })
  ).toBeVisible()
  await expect(page.getByRole('button', { name: 'This computer', exact: true })).toBeVisible()
})
