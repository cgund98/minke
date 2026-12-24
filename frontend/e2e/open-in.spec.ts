import { mkdir, rm, writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import type { Page } from '@playwright/test'
import { expect, expectIdle, startedWith, test } from './projects'

// Opening a worktree and its files in other apps. The shell of the tests only notes what it is asked.

const worktreeOf = (repository: string) => join(repository, '.minke', 'worktrees', 'first')
const sidebar = (page: Page) => page.getByRole('complementary')

async function choose(page: Page, menu: string, app: string) {
  await page.getByRole('button', { name: menu }).click()
  await page.getByRole('group', { name: 'Open in' }).getByRole('menuitem', { name: app }).click()
}

test('opens the worktree from the session menu', async ({ page, shell, repository }) => {
  await startedWith(page, shell, repository, 'say hi')
  await expectIdle(page, 'first')

  await page.getByRole('button', { name: 'Session actions' }).click()
  const apps = page.getByRole('group', { name: 'Open in' }).getByRole('menuitem')
  await expect(apps).toHaveText(['Zed', 'Finder'])
  await page.keyboard.press('Escape')

  await choose(page, 'Session actions', 'Zed')
  const folder = worktreeOf(repository)
  await expect.poll(() => shell.opened).toEqual([{ app: 'zed', folder }])

  shell.cannotOpen = 'Zed is not installed.'
  await choose(page, 'Session actions', 'Zed')
  await expect(page.getByText('Zed is not installed.')).toBeVisible()
  shell.cannotOpen = ''
  await choose(page, 'Session actions', 'Finder')
  await expect(page.getByText('Zed is not installed.')).toHaveCount(0)

  // An editor that was installed meanwhile is there when the person comes back.
  shell.apps = ['cursor', 'zed', 'finder']
  await page.evaluate(() => window.dispatchEvent(new Event('focus')))
  await choose(page, 'Session actions', 'Cursor')
  await expect.poll(() => shell.opened.at(-1)).toEqual({ app: 'cursor', folder })
})

test('opens a file from its menu, while it is there', async ({ page, shell, repository }) => {
  const { chat } = await startedWith(page, shell, repository, 'say See `src/a.ts`.')
  await expectIdle(page, 'first')
  const folder = worktreeOf(repository)
  await mkdir(join(folder, 'src'), { recursive: true })
  await writeFile(join(folder, 'src', 'a.ts'), 'const a = 1\n')
  await chat.getByRole('link', { name: 'src/a.ts' }).click()
  await expect(sidebar(page).getByText('const a = 1')).toBeVisible()

  await choose(page, 'File actions', 'Zed')
  await expect.poll(() => shell.opened).toEqual([{ app: 'zed', folder, file: 'src/a.ts' }])

  // Finder has an item of its own there.
  await page.getByRole('button', { name: 'File actions' }).click()
  await expect(page.getByRole('menuitem', { name: 'Finder' })).toHaveText(['Show in Finder'])
  await page.keyboard.press('Escape')

  await rm(join(folder, 'src', 'a.ts'))
  await expect(sidebar(page)).toContainText('This file is not in the worktree.')
  await page.getByRole('button', { name: 'File actions' }).click()
  await expect(page.getByRole('menuitem', { name: 'Copy path' })).toBeVisible()
  await expect(page.getByRole('menuitem', { name: 'Zed' })).toHaveCount(0)
})

test('opens a picture from its menu', async ({ page, shell, repository }) => {
  const { chat } = await startedWith(page, shell, repository, 'say See `docs/dot.png`.')
  await expectIdle(page, 'first')
  const folder = worktreeOf(repository)
  await mkdir(join(folder, 'docs'), { recursive: true })
  const dot =
    'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='
  await writeFile(join(folder, 'docs', 'dot.png'), Buffer.from(dot, 'base64'))
  await chat.getByRole('link', { name: 'docs/dot.png' }).click()
  await expect(sidebar(page).getByRole('img', { name: 'dot.png' })).toBeVisible()

  await choose(page, 'File actions', 'Zed')
  await expect.poll(() => shell.opened).toEqual([{ app: 'zed', folder, file: 'docs/dot.png' }])
})

test('settings turn off apps for the menus', async ({ page, shell, repository }) => {
  shell.apps = ['vscode', 'zed', 'finder']
  await startedWith(page, shell, repository, 'say hi')
  await expectIdle(page, 'first')
  const settings = page.getByRole('dialog', { name: 'Settings' })
  const apps = page.getByRole('group', { name: 'Open in' }).getByRole('menuitem')

  await page.getByRole('button', { name: 'Settings' }).click()
  for (const app of ['VS Code', 'Zed', 'Finder'])
    await expect(settings.getByRole('switch', { name: app })).toBeChecked()
  await settings.getByRole('switch', { name: 'VS Code' }).click()
  await page.keyboard.press('Escape')
  await page.getByRole('button', { name: 'Session actions' }).click()
  await expect(apps).toHaveText(['Zed', 'Finder'])

  await page.reload()
  await page.getByRole('button', { name: 'Session actions' }).click()
  await expect(apps).toHaveText(['Zed', 'Finder'])
  await page.keyboard.press('Escape')

  await page.getByRole('button', { name: 'Settings' }).click()
  await expect(settings.getByRole('switch', { name: 'VS Code' })).not.toBeChecked()
  await settings.getByRole('switch', { name: 'Zed' }).click()
  await settings.getByRole('switch', { name: 'Finder' }).click()
  await page.keyboard.press('Escape')
  await page.getByRole('button', { name: 'Session actions' }).click()
  await expect(page.getByRole('menuitem', { name: 'Copy worktree path' })).toBeVisible()
  await expect(apps).toHaveCount(0)
})
