import { writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import type { Page } from '@playwright/test'
import { button, comeBack, commitFile, git, openWindow, sidebar, start } from './branches'
import { comment, GitHub, passed } from './github'
import { chat, expect, navbar, strip, test } from './projects'

// Code reviews on a fake GitHub, with real repositories. The test plays the reviewers.

test.use({ expectedErrors: /status of (409|502|503)/ })

const next = (page: Page, name: string) => strip(page).getByRole('button', { name, exact: true })
const row = (page: Page) => navbar(page).getByRole('button', { name: /^first/ })

/** Waits until Minke has asked GitHub again. It asks more often while somebody looks. */
const noticed = (page: Page, check: () => Promise<void>) =>
  expect(async () => {
    await comeBack(page)
    await check()
  }).toPass({ timeout: 40_000, intervals: [1_000] })

test('from the first change to a code review that is merged on the host', async ({
  page,
  shell,
  repository
}) => {
  test.slow() // Minke does not ask GitHub all the time.
  const hub = await GitHub.open(shell, repository)
  const worktree = await start(page, shell, repository)
  await commitFile(worktree, 'retry.ts', 'export const retries = 3\n', 'Retry three times')
  await comeBack(page)
  await next(page, 'Push').click()
  await expect(strip(page)).toContainText('Pushed, no code review yet')
  await expect(row(page)).toContainText('Pushed, no review')

  await next(page, 'Create review').click()
  const title = sidebar(page).getByRole('textbox', { name: 'Code review title' })
  await expect(title).toBeFocused()
  await expect(title).toHaveValue('Retry three times')
  await title.fill('Retry webhooks')
  await expect(sidebar(page)).toContainText('From first into main.')
  await page.keyboard.press('Enter')
  await expect(strip(page)).toContainText('Review #12 open')
  await expect(row(page)).toContainText('Review #12 open')
  expect(await hub.review()).toMatchObject({ title: 'Retry webhooks', baseRefName: 'main' })

  await sidebar(page)
    .getByRole('button', { name: /^Review #12/ })
    .click()
  await hub.change({ reviewDecision: 'APPROVED', commits: passed('test') })
  await noticed(page, () =>
    expect(strip(page)).toContainText('Review #12 approved, checks passed', { timeout: 500 })
  )
  await next(page, 'Open on GitHub').click()
  await expect.poll(() => shell.openedPages).toEqual(['https://github.com/acme/app/pull/12'])

  await hub.change({ state: 'MERGED' })
  await noticed(page, () =>
    expect(strip(page)).toContainText('Review #12 merged', { timeout: 500 })
  )
  await expect(row(page)).toContainText('Review #12 merged')
  await next(page, 'Archive').click()
  await expect(row(page)).toBeHidden()
})

test('from feedback to a force push, by keyboard', async ({ page, shell, repository }) => {
  test.slow()
  const hub = await GitHub.open(shell, repository)
  const worktree = await start(page, shell, repository)
  await commitFile(worktree, 'retry.ts', 'export const retries = 3\n', 'Retry three times')
  await openWindow(page, 'Branch')
  await button(page, 'Push').press('Enter')
  // The suggested text is on the screen already, so the button creates it at once.
  await expect(button(page, 'Create review')).toBeFocused()
  await expect(sidebar(page).getByRole('textbox', { name: 'Code review title' })).toHaveValue(
    'Retry three times'
  )
  await page.keyboard.press('Enter')
  await expect(strip(page)).toContainText('Review #12 open')

  await hub.change({
    reviewThreads: {
      nodes: [comment('c1', 'priya', 'Why three?'), comment('c2', 'tomasz', 'Nice')]
    }
  })
  await sidebar(page)
    .getByRole('button', { name: /^Review #12/ })
    .press('Enter')
  await noticed(page, () =>
    expect(strip(page)).toContainText('2 new comments on review #12', { timeout: 500 })
  )
  await expect(row(page)).toContainText('2 new comments')
  await sidebar(page).getByRole('checkbox', { name: /Nice/ }).press('Space')
  await button(page, 'Send 1 to Claude').press('Enter')

  const feedback = chat(page).getByRole('region', { name: /^Address this feedback on review #12/ })
  await expect(feedback).toContainText('Why three?')
  await expect(feedback).not.toContainText('Nice')
  await expect(chat(page)).toContainText('Addressed it')
  // Also while something else is the next step.
  await expect(strip(page)).toContainText('1 file changed')
  await sidebar(page).getByRole('tab', { name: 'Branch' }).press('Enter')
  await expect(button(page, 'Review #12 1 new comment')).toBeVisible()

  const old = git(hub.origin, 'rev-parse', 'first')
  await next(page, 'Commit').press('Enter')
  await expect(button(page, 'Squash and force push')).toBeFocused()
  await page.keyboard.press('Enter')
  await expect.poll(() => git(hub.origin, 'rev-parse', 'first')).not.toBe(old)
  expect(git(hub.origin, 'log', '--format=%s', 'main..first')).toBe('Retry three times')
  await expect(strip(page)).toContainText('1 new comment on review #12')
})

test('signed out of the host, everything but code reviews works', async ({
  page,
  shell,
  repository
}) => {
  const hub = await GitHub.open(shell, repository)
  await hub.signOut()
  const worktree = await start(page, shell, repository)
  await writeFile(join(worktree, 'retry.ts'), 'retry\n')
  await openWindow(page, 'Branch')
  await button(page, 'Commit').click()
  await button(page, 'Push').click()
  await expect(sidebar(page).getByRole('list', { name: 'Commits on origin' })).toBeVisible()
  await expect(sidebar(page)).toContainText('gh auth login')
  await expect(button(page, 'No code review yet')).toBeDisabled()
  await expect(button(page, 'Create review')).toBeHidden()
})
