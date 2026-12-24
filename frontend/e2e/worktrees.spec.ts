import { execFileSync } from 'node:child_process'
import { existsSync } from 'node:fs'
import { chmod, mkdir, rename, rm, writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import type { Page } from '@playwright/test'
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

// Worktrees and branches of real repositories. The test plays the agent and the colleagues.

// The browser itself logs each request that the API refuses.
test.use({ expectedErrors: /status of (409|502)/ })

const git = (folder: string, ...args: string[]) =>
  execFileSync('git', ['-C', folder, ...args], { encoding: 'utf8', stdio: 'pipe' }).trim()

const sidebar = (page: Page) => page.getByRole('complementary')
const button = (page: Page, name: string) =>
  sidebar(page).getByRole('button', { name, exact: true })

/** An empty repository beside the project, as its origin. */
function addOrigin(repository: string): string {
  const origin = join(repository, '..', 'origin.git')
  execFileSync('git', ['init', '-q', '--bare', '-b', 'main', origin])
  git(repository, 'remote', 'add', 'origin', origin)
  git(repository, 'push', '-q', 'origin', 'main')
  return origin
}

/** Starts the session "first", and returns the folder of its worktree. */
async function start(page: Page, shell: Shell, repository: string): Promise<string> {
  await page.goto('/')
  await openProject(page, shell, repository)
  await startSession(page, 'first', 'say hi')
  await expectIdle(page, 'first')
  return join(repository, '.minke', 'worktrees', 'first')
}

async function openWindow(page: Page, name: 'Branch' | 'Changes') {
  await page.getByRole('button', { name: 'Show sidebar' }).click()
  await sidebar(page)
    .getByRole('button', { name: new RegExp(`^${name}`) })
    .click()
}

/** Minke looks at the branch again when the person comes back to its window. */
const comeBack = (page: Page) => page.evaluate(() => window.dispatchEvent(new Event('focus')))

const subjects = (folder: string, of: string) =>
  git(folder, 'log', '--format=%s', `main..${of}`).split('\n')

test('a session works in a worktree of its own, from the branch that was chosen', async ({
  page,
  shell,
  repository
}) => {
  git(repository, 'branch', 'develop')
  await page.goto('/')
  await openProject(page, shell, repository)
  const source = page.getByRole('button', { name: /^Source branch/ })
  await expect(source).toContainText('main')
  await source.click()
  await page.getByRole('option', { name: 'develop' }).click()
  await startSession(page, 'first', 'say hi')
  await expectIdle(page, 'first')

  const worktree = join(repository, '.minke', 'worktrees', 'first')
  expect(git(worktree, 'branch', '--show-current')).toBe('first')
  expect(git(repository, 'branch', '--show-current')).toBe('main')
  expect(git(repository, 'status', '--porcelain')).toBe('')
  await openWindow(page, 'Branch')
  await expect(sidebar(page)).toContainText('first → develop')
})

test('shows changes, commits them, and pushes', async ({ page, shell, repository }) => {
  const origin = addOrigin(repository)
  const worktree = await start(page, shell, repository)
  await openWindow(page, 'Changes')
  await expect(sidebar(page)).toContainText('No changes yet.')

  await writeFile(join(worktree, 'retry.ts'), 'export const retries = 3\n')
  await comeBack(page)
  await expect(sidebar(page)).toContainText('export const retries = 3')
  await expect(navbar(page).getByRole('button', { name: /^first/ })).toContainText('+1')

  await sidebar(page).getByRole('button', { name: 'Open a window' }).click()
  await page.getByRole('menuitem', { name: 'Branch' }).click()
  const message = sidebar(page).getByRole('textbox', { name: 'Commit message' })
  await expect(message).toHaveValue(/retry\.ts/)
  await message.fill('Retry three times')
  await button(page, 'Commit').click()
  await expect(sidebar(page)).toContainText('Nothing is on origin yet.')
  await button(page, 'Push').click()

  await expect(sidebar(page).getByRole('list', { name: 'Commits on origin' })).toContainText(
    'Retry three times'
  )
  expect(subjects(origin, 'first')).toEqual(['Retry three times'])
})

test('the strip leads from a change to a push', async ({ page, shell, repository }) => {
  const origin = addOrigin(repository)
  const worktree = await start(page, shell, repository)
  const next = (name: string) => strip(page).getByRole('button', { name, exact: true })
  await expect(next('Commit')).toBeHidden()

  await writeFile(join(worktree, 'retry.ts'), 'export const retries = 3\n')
  await comeBack(page)
  await expect(strip(page)).toContainText('1 file changed +1 −0 uncommitted')
  await next('1 file changed +1 −0 uncommitted').click()
  await expect(sidebar(page)).toContainText('export const retries = 3')

  await next('Commit').click()
  await expect(sidebar(page).getByRole('textbox', { name: 'Commit message' })).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(strip(page)).toContainText('Committed, not pushed')
  await next('Push').click()
  // Once it is on origin, there is nothing left to do.
  await expect(strip(page)).not.toContainText(/not pushed|Pushing/)
  expect(subjects(origin, 'first')).toEqual(['Update retry.ts'])
  await expect(page.getByRole('textbox', { name: 'Message Claude' })).toBeFocused()

  git(worktree, 'commit', '-q', '--amend', '-m', 'Retry')
  await comeBack(page)
  await expect(strip(page)).toContainText('1 commit, replacing 1 on origin')
  await next('Force push').click()
  await expect.poll(() => subjects(origin, 'first')).toEqual(['Retry'])
})

test('the strip gives way to Claude, and says why a push failed', async ({
  page,
  shell,
  repository
}) => {
  const origin = addOrigin(repository)
  const worktree = await start(page, shell, repository)
  const next = (name: string) => strip(page).getByRole('button', { name, exact: true })
  await writeFile(join(worktree, 'retry.ts'), 'retry\n')
  await page.getByRole('textbox', { name: 'Message Claude' }).fill('hang')
  await page.keyboard.press('Enter')
  await expect(strip(page)).toContainText('Working')
  await expect(next('Commit')).toBeHidden()
  await next('Stop').click()
  await expect(next('Commit')).toBeVisible()

  git(worktree, 'add', '-A')
  git(worktree, 'commit', '-q', '-m', 'Retry')
  await comeBack(page)
  await rename(origin, `${origin}.gone`)
  await next('Push').click()
  await next('View branch').click()
  await expect(sidebar(page).getByRole('alert')).toBeVisible()
})

test('squashes three commits, and says what a force push replaces', async ({
  page,
  shell,
  repository
}) => {
  const origin = addOrigin(repository)
  const worktree = await start(page, shell, repository)
  for (const name of ['one', 'two', 'three']) {
    await writeFile(join(worktree, name), name)
    git(worktree, 'add', '-A')
    git(worktree, 'commit', '-q', '-m', name)
  }
  await openWindow(page, 'Branch')
  await expect(button(page, 'Push 3 commits')).toBeVisible()
  await button(page, 'Squash and push').click()
  await expect(sidebar(page).getByRole('list', { name: 'Commits on origin' })).toContainText('one')
  expect(subjects(origin, 'first')).toEqual(['one'])
  const old = git(origin, 'rev-parse', 'first')

  await writeFile(join(worktree, 'four'), 'four')
  await comeBack(page)
  await expect(sidebar(page)).toContainText(`replaces ${old.slice(0, 7)} on origin`)
  await button(page, 'Squash and force push').click()
  await expect(sidebar(page)).not.toContainText('1 file changed')
  await expect.poll(() => git(origin, 'rev-parse', 'first')).not.toBe(old)
  expect(subjects(origin, 'first')).toEqual(['one'])
  expect(git(origin, 'ls-tree', '--name-only', 'first').split('\n')).toHaveLength(4)
})

test('keeps what someone else has pushed', async ({ page, shell, repository }) => {
  const origin = addOrigin(repository)
  const worktree = await start(page, shell, repository)
  await writeFile(join(worktree, 'mine'), 'mine')
  await openWindow(page, 'Branch')
  await button(page, 'Commit').click()
  await button(page, 'Push').click()
  await expect(sidebar(page).getByRole('list', { name: 'Commits on origin' })).toBeVisible()

  const colleague = join(repository, '..', 'colleague')
  execFileSync('git', ['clone', '-q', '-b', 'first', origin, colleague])
  git(colleague, 'config', 'user.name', 'Priya')
  git(colleague, 'config', 'user.email', 'priya@example.com')
  await writeFile(join(colleague, 'theirs'), 'theirs')
  git(colleague, 'add', '-A')
  git(colleague, '-c', 'commit.gpgsign=false', 'commit', '-q', '-m', 'Fix a typo')
  git(colleague, 'push', '-q')

  await writeFile(join(worktree, 'more'), 'more')
  await comeBack(page)
  await button(page, 'Squash and force push').click()
  await expect(sidebar(page)).toContainText('Priya pushed 1 commit after your last push')
  expect(git(origin, 'log', '-1', '--format=%s', 'first')).toBe('Fix a typo')

  await button(page, 'Bring it in').click()
  await button(page, 'Force push').click()
  await expect
    .poll(() => git(origin, 'rev-parse', 'first'))
    .toBe(git(worktree, 'rev-parse', 'HEAD'))
  expect(git(origin, 'ls-tree', '--name-only', 'first').split('\n')).toEqual([
    'mine',
    'more',
    'theirs'
  ])
})

test('a hook that stops a commit can be fixed by Claude, or left out', async ({
  page,
  shell,
  repository
}) => {
  const hook = join(repository, '.git', 'hooks', 'pre-commit')
  await mkdir(join(hook, '..'), { recursive: true })
  await writeFile(hook, '#!/bin/sh\necho "no-console: src/index.ts"\nexit 1\n')
  await chmod(hook, 0o755)
  const worktree = await start(page, shell, repository)
  await writeFile(join(worktree, 'index.ts'), 'console.log(1)')
  await openWindow(page, 'Branch')
  await sidebar(page).getByRole('textbox', { name: 'Commit message' }).fill('Log it')
  await button(page, 'Commit').click()
  await expect(sidebar(page).getByRole('region', { name: 'Hook output' })).toContainText(
    'no-console'
  )

  await button(page, 'Commit without the hook').click()
  await expect(sidebar(page).getByRole('list', { name: 'Commits to push' })).toContainText('Log it')
  await expect(sidebar(page)).toContainText('no remote called origin')

  await writeFile(join(worktree, 'index.ts'), 'console.log(2)')
  await comeBack(page)
  await button(page, 'Commit').click()
  await button(page, 'Ask Claude to fix').click()
  await expect(chat(page)).toContainText('A hook stopped the commit')
})

test('a message that Git could not save stays in its form', async ({ page, shell, repository }) => {
  const folder = await start(page, shell, repository)
  git(folder, 'commit', '-q', '--allow-empty', '-m', 'Old words')
  await openWindow(page, 'Branch')
  await button(page, 'Old words').click()
  await sidebar(page).getByRole('button', { name: /^Edit/ }).click()
  const message = sidebar(page).getByRole('textbox', { name: 'Message of this commit' })
  await message.fill('New words')

  git(repository, 'config', 'gpg.program', 'false')
  git(repository, 'config', 'commit.gpgsign', 'true')
  await button(page, 'Save message').click()
  await expect(sidebar(page).getByRole('alert')).toContainText('Git could not commit')
  await expect(message).toHaveValue('New words')

  git(repository, 'config', 'commit.gpgsign', 'false')
  await button(page, 'Save message').click()
  await expect(message).toBeHidden()
  expect(subjects(folder, 'first')).toEqual(['New words'])
})

test('Claude writes the message when asked', async ({ page, shell, repository }) => {
  const worktree = await start(page, shell, repository)
  await writeFile(join(worktree, 'retry.ts'), 'retry\n')
  await openWindow(page, 'Branch')
  const subject = sidebar(page).getByRole('textbox', { name: 'Commit message' })
  await expect(subject).toHaveValue('Update retry.ts')
  await subject.fill('Mine')

  await button(page, 'Write with Claude').press('Enter')
  await expect(subject).toHaveValue('Written by the agent')
  await expect(sidebar(page).getByRole('textbox', { name: 'Description' })).toHaveValue(
    'It says why.'
  )
  await expect(button(page, 'Write with Claude')).toBeFocused()
  await button(page, 'Put the old text back').click()
  await expect(subject).toHaveValue('Mine')
  await button(page, 'Write with Claude').click()
  await expect(subject).toHaveValue('Written by the agent')
  await button(page, 'Commit').click()
  await expect.poll(() => subjects(worktree, 'first')).toEqual(['Written by the agent'])

  await writeFile(join(worktree, 'usage-limit.ts'), 'x\n')
  await comeBack(page)
  await expect(subject).toHaveValue('Update usage-limit.ts')
  await button(page, 'Write with Claude').click()
  await expect(sidebar(page).getByRole('alert')).toHaveText("You've hit your limit.")
  await expect(subject).toHaveValue('Update usage-limit.ts')
})

test('writing a message can be stopped', async ({ page, shell, repository }) => {
  const worktree = await start(page, shell, repository)
  await writeFile(join(worktree, 'retry.ts'), 'retry\n')
  await page.route('**/branch/message', () => {}) // Never answers.
  await openWindow(page, 'Branch')
  const subject = sidebar(page).getByRole('textbox', { name: 'Commit message' })
  await button(page, 'Write with Claude').click()
  await expect(sidebar(page).getByText('Claude is writing')).toBeVisible()
  await expect(subject).toBeDisabled()
  await button(page, 'Stop writing').click()
  await expect(subject).toBeEnabled()
  await expect(subject).toHaveValue('Update retry.ts')
  await expect(sidebar(page).getByRole('alert')).toBeHidden()

  // A commit is not held up, and ends the writing too.
  await button(page, 'Write with Claude').click()
  await button(page, 'Commit').click()
  await expect.poll(() => subjects(worktree, 'first')).toEqual(['Update retry.ts'])
  await expect(sidebar(page).getByText('Claude is writing')).toBeHidden()
})

test('brings back a worktree that was deleted', async ({ page, shell, repository }) => {
  const worktree = await start(page, shell, repository)
  await writeFile(join(worktree, 'kept'), 'kept')
  git(worktree, 'add', '-A')
  git(worktree, 'commit', '-q', '-m', 'Keep it')
  await rm(worktree, { recursive: true })

  const error = chat(page).getByRole('region', { name: 'Error' })
  await expect(error).toContainText('The worktree was deleted', { timeout: 15_000 })
  await expect(error).toContainText('.minke/worktrees/first is gone')
  await expect(navbar(page).getByRole('button', { name: /^first/ })).toContainText(
    'Worktree deleted'
  )
  await error.getByRole('button', { name: 'Restore worktree' }).click()
  await expect(error).toBeHidden()
  expect(existsSync(join(worktree, 'kept'))).toBe(true)

  await page.getByRole('textbox', { name: 'Message Claude' }).fill('say Still here')
  await page.keyboard.press('Enter')
  await expect(chat(page).getByText('Still here', { exact: true })).toBeVisible()
})

test('a worktree that comes back by itself needs no button', async ({
  page,
  shell,
  repository
}) => {
  const worktree = await start(page, shell, repository)
  const trash = join(repository, '..', 'trash')
  await rename(worktree, trash)
  const error = chat(page).getByRole('region', { name: 'Error' })
  await expect(error).toContainText('The worktree was deleted', { timeout: 15_000 })
  await rename(trash, worktree)
  await expect(error).toBeHidden({ timeout: 15_000 })
})

test('deleting a session says what is lost, and keeps the branch', async ({
  page,
  shell,
  repository
}) => {
  const worktree = await start(page, shell, repository)
  await writeFile(join(worktree, 'draft'), 'draft')
  await comeBack(page)
  await expect(navbar(page).getByRole('button', { name: /^first/ })).toContainText('+1')
  await page.getByRole('button', { name: 'Session actions' }).click()
  await page.getByRole('menuitem', { name: 'Delete session…' }).click()
  const dialog = page.getByRole('alertdialog')
  await expect(dialog).toContainText('1 file is not committed, and will be lost.')
  await dialog.getByRole('button', { name: 'Delete session' }).click()

  await expect(navbar(page).getByRole('button', { name: /^first/ })).toBeHidden()
  await expect.poll(() => existsSync(worktree)).toBe(false)
  expect(git(repository, 'branch', '--list', 'first')).toContain('first')
})
