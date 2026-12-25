import { writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import type { Page } from '@playwright/test'
import { addOrigin, comeBack, git, openWindow, sidebar } from './branches'
import {
  chat,
  expect,
  expectIdle,
  navbar,
  openProject,
  startSession,
  strip,
  test
} from './projects'
import type { Shell } from './shell'

// Sessions without a worktree, in the folder of a real repository.

const windows = (page: Page) => sidebar(page).getByRole('button')

/** Starts a session called "Tidy up" in the project's own folder. */
async function startInProject(page: Page, shell: Shell, repository: string, message: string) {
  await page.goto('/')
  await openProject(page, shell, repository)
  await page.getByRole('combobox', { name: 'Folder: New worktree' }).click()
  await page.getByRole('option', { name: 'Project folder' }).click()
  const name = page.getByRole('textbox', { name: 'Session name' })
  await expect(page.getByText('It asks before it runs a command.')).toBeVisible()
  await expect(page.getByRole('button', { name: /^Source branch/ })).toBeHidden()
  await expect(page.getByRole('combobox', { name: /^Sandbox/ })).toBeHidden()
  await name.fill('Tidy up')
  await page.keyboard.press('Enter')
  await page.keyboard.type(message)
  await page.keyboard.press('Enter')
  await expect(page.getByRole('heading', { name: 'Tidy up' })).toBeVisible()
}

test('a session in the project folder shows no Git, and leaves the folder when it is deleted', async ({
  page,
  shell,
  repository
}) => {
  addOrigin(repository)
  await writeFile(join(repository, 'mine.txt'), 'not committed\n')
  const refused: string[] = []
  page.on('request', (request) => {
    if (/\/(branch|changes|code-review)(\/|\?|$)/.test(request.url())) refused.push(request.url())
  })
  await startInProject(page, shell, repository, 'say hello')
  await expectIdle(page, 'Tidy up')
  await expect(chat(page)).toContainText('hello')

  // Also with changes in the folder, which are the person's.
  await writeFile(join(repository, 'more.txt'), 'also not committed\n')
  await comeBack(page)
  await expectIdle(page, 'Tidy up')
  await expect(strip(page)).not.toContainText(/uncommitted|Commit|Push|review/)
  await page.getByRole('button', { name: 'Show sidebar' }).click()
  for (const name of [/^Files/, /^Activity/, /^Terminal/, /^Environment/])
    await expect(windows(page).filter({ hasText: name })).toBeVisible()
  for (const name of [/^Changes/, /^Branch/, /^Code review/])
    await expect(windows(page).filter({ hasText: name })).toHaveCount(0)
  await windows(page)
    .filter({ hasText: /^Files/ })
    .click()
  await expect(sidebar(page).getByRole('button', { name: 'mine.txt' })).toBeVisible()
  // The list follows, although there is no branch to read again.
  await writeFile(join(repository, 'later.txt'), 'later\n')
  await comeBack(page)
  await expect(sidebar(page).getByRole('button', { name: 'later.txt' })).toBeVisible()
  expect(refused).toEqual([])

  const before = git(repository, 'status', '--porcelain')
  await page.getByRole('button', { name: 'Session actions' }).click()
  await expect(page.getByRole('menuitem', { name: 'Copy folder path' })).toBeVisible()
  await page.getByRole('menuitem', { name: 'Delete session…' }).click()
  const dialog = page.getByRole('alertdialog')
  await expect(dialog).toContainText('The project folder and all files in it stay.')
  await expect(dialog).not.toContainText(/worktree|lost|branch/)
  await dialog.getByRole('button', { name: 'Delete session' }).click()
  await expect(navbar(page).getByRole('button', { name: /^Tidy up/ })).toBeHidden()
  expect(git(repository, 'status', '--porcelain')).toBe(before)
  expect(before).toContain('mine.txt')
  expect(git(repository, 'worktree', 'list').split('\n')).toHaveLength(1)
})

test('a name can be changed for the other kind of folder, and both kinds live side by side', async ({
  page,
  shell,
  repository
}) => {
  await startInProject(page, shell, repository, 'say one')
  await navbar(page).getByRole('button', { name: 'New session in app' }).click()
  const folder = page.getByRole('combobox', { name: /^Folder/ })
  await folder.click()
  await page.getByRole('option', { name: 'Project folder' }).click()
  await page.getByRole('textbox', { name: 'Session name' }).fill('Tidy up')
  await expect(page.getByText('Tidy up already exists in app.')).toBeVisible()
  await page.getByRole('textbox', { name: 'Session name' }).fill('fix it')
  await folder.click()
  await page.getByRole('option', { name: 'New worktree' }).click()
  await expect(page.getByRole('textbox', { name: 'Worktree name' })).toHaveValue('fix-it')

  // This one also runs on this computer, and keeps everything about its branch.
  await startSession(page, 'first', 'say hi')
  await expectIdle(page, 'first')
  await writeFile(join(repository, '.minke', 'worktrees', 'first', 'a.txt'), 'a\n')
  await comeBack(page)
  await expect(strip(page)).toContainText('uncommitted')
  await openWindow(page, 'Branch')
  await expect(sidebar(page)).toContainText('first → main')
})
