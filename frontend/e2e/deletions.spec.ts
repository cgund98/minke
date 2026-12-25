import type { Page } from '@playwright/test'
import { existsSync } from 'node:fs'
import { rename, writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import { git, sidebar, start } from './branches'
import type { Shell } from './shell'
import { chat, expect, expectIdle, navbar, startSession, test } from './projects'

// What happens after "Delete session", which does not wait for the end.

// The browser itself logs each request that the API refuses.
test.use({ expectedErrors: /status of (404|409)/ })

const row = (page: Page, name: string) =>
  navbar(page).getByRole('button', { name: new RegExp(`^${name}`) })
const deletion = (page: Page) => page.getByRole('main', { name: 'Deletion' })

async function remove(page: Page) {
  await page.getByRole('button', { name: 'Session actions' }).click()
  await page.getByRole('menuitem', { name: 'Delete session…' }).click()
  await page.getByRole('alertdialog').getByRole('button', { name: 'Delete session' }).click()
  await expect(page.getByRole('alertdialog')).toBeHidden()
}

/** Starts "first" and "second", and opens the first. */
async function startTwo(page: Page, shell: Shell, repository: string) {
  const worktree = await start(page, shell, repository)
  await navbar(page).getByRole('button', { name: 'New session in app' }).click()
  await startSession(page, 'second', 'say hi')
  await expectIdle(page, 'second')
  await row(page, 'first').click()
  await expect(page.getByRole('heading', { name: 'first' })).toBeVisible()
  return worktree
}

/** The same, and makes the shell of the first one leave a file as it is stopped. */
async function startWithLateChange(page: Page, shell: Shell, repository: string) {
  const worktree = await startTwo(page, shell, repository)
  await page.getByRole('button', { name: 'Show sidebar' }).click()
  await sidebar(page).getByRole('button', { name: 'Open a window' }).click()
  await page.getByRole('menuitem', { name: 'Terminal' }).click()
  const screen = sidebar(page).locator('.xterm-rows')
  await expect(screen).toContainText('$')
  // It takes a moment, so that there is time to see the row.
  await page.keyboard.type(`trap 'sleep 1; echo late > late.txt; exit' HUP; echo "(tra""pped)"\n`)
  await expect(screen).toContainText('(trapped)')
  return worktree
}

test('the next session opens at once, and a problem waits in the row', async ({
  page,
  shell,
  repository
}) => {
  const worktree = await startWithLateChange(page, shell, repository)
  await page.getByRole('textbox', { name: 'Message Claude' }).fill('Half a thought')
  await remove(page)

  await expect(page.getByRole('heading', { name: 'second' })).toBeVisible()
  await expect(row(page, 'first')).toContainText('Deleting')
  await expect(row(page, 'first')).toContainText('Not deleted yet')

  await row(page, 'first').click()
  await expect(deletion(page)).toContainText('first was not deleted')
  await page.reload()
  await expect(deletion(page)).toContainText('1 file is not committed, and would be lost.')
  await expect(deletion(page)).toContainText(worktree)
  await deletion(page).getByRole('button', { name: 'Keep session' }).click()

  await expect(chat(page)).toBeVisible()
  await expect(row(page, 'first')).not.toContainText('deleted')
  expect(existsSync(join(worktree, 'late.txt'))).toBe(true)
})

test('what was written late can be deleted anyway', async ({ page, shell, repository }) => {
  const worktree = await startWithLateChange(page, shell, repository)
  await remove(page)
  await expect(row(page, 'first')).toContainText('Not deleted yet')
  await row(page, 'first').click()
  await expect(deletion(page)).toContainText('1 file is not committed')
  await writeFile(join(worktree, 'later.txt'), 'later')
  await deletion(page).getByRole('button', { name: 'Delete anyway' }).click()
  await expect(deletion(page)).toContainText('2 files are not committed')
  expect(existsSync(join(worktree, 'later.txt'))).toBe(true)
  await deletion(page).getByRole('button', { name: 'Delete anyway' }).click()

  await expect(row(page, 'first')).toBeHidden()
  await expect(page.getByRole('heading', { name: 'second' })).toBeVisible()
  expect(existsSync(worktree)).toBe(false)
  expect(git(repository, 'branch', '--list', 'first')).toContain('first')
})

test('a folder that cannot be reached can be left', async ({ page, shell, repository }) => {
  const worktree = await startTwo(page, shell, repository)
  await page.getByRole('button', { name: 'Session actions' }).click()
  await page.getByRole('menuitem', { name: 'Delete session…' }).click()
  // Before Minke has noticed. Otherwise the dialog says that the folder stays.
  await rename(repository, `${repository}-away`)
  await page.getByRole('alertdialog').getByRole('button', { name: 'Delete session' }).click()

  await expect(row(page, 'first')).toContainText('Not deleted yet')
  await row(page, 'first').click()
  await expect(deletion(page)).toContainText('The repository is not at its place')
  await deletion(page).getByRole('button', { name: 'Leave the folder' }).click()
  await expect(row(page, 'first')).toBeHidden()
  await expect(page.getByRole('heading', { name: 'second' })).toBeVisible()

  await rename(`${repository}-away`, repository)
  expect(existsSync(worktree)).toBe(true)
})
