import { execFileSync } from 'node:child_process'
import { writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import type { Page } from '@playwright/test'
import { expectIdle, openProject, startSession } from './projects'
import type { Shell } from './shell'

// What several tests do with the branch of a session, in the window and beside it.

export const git = (folder: string, ...args: string[]) =>
  execFileSync('git', ['-C', folder, ...args], { encoding: 'utf8', stdio: 'pipe' }).trim()

export const sidebar = (page: Page) => page.getByRole('complementary')
export const button = (page: Page, name: string) =>
  sidebar(page).getByRole('button', { name, exact: true })

/** An empty repository beside the project, as its origin. */
export function addOrigin(repository: string): string {
  const origin = join(repository, '..', 'origin.git')
  execFileSync('git', ['init', '-q', '--bare', '-b', 'main', origin])
  git(repository, 'remote', 'add', 'origin', origin)
  git(repository, 'push', '-q', 'origin', 'main')
  return origin
}

/** Starts the session "first", and returns the folder of its worktree. */
export async function start(page: Page, shell: Shell, repository: string): Promise<string> {
  await page.goto('/')
  await openProject(page, shell, repository)
  await startSession(page, 'first', 'say hi')
  await expectIdle(page, 'first')
  return join(repository, '.minke', 'worktrees', 'first')
}

export async function openWindow(page: Page, name: 'Branch' | 'Changes' | 'Code review') {
  await page.getByRole('button', { name: 'Show sidebar' }).click()
  await sidebar(page)
    .getByRole('button', { name: new RegExp(`^${name}`) })
    .click()
}

/** Minke looks at the branch again when the person comes back to its window. */
export const comeBack = (page: Page) =>
  page.evaluate(() => window.dispatchEvent(new Event('focus')))

export const subjects = (folder: string, of: string) =>
  git(folder, 'log', '--format=%s', `main..${of}`).split('\n')

/** Commits one file, and returns the commit. */
export async function commitFile(folder: string, name: string, content: string, subject: string) {
  await writeFile(join(folder, name), content)
  git(folder, 'add', '-A')
  git(folder, '-c', 'commit.gpgsign=false', 'commit', '-q', '-m', subject)
  return git(folder, 'rev-parse', 'HEAD')
}

/** What a commit has in its ⋯. */
export async function choose(page: Page, subject: string, item: string) {
  await sidebar(page)
    .getByRole('button', { name: `Change ${subject}`, exact: true })
    .press('Enter')
  await page.getByRole('menuitem', { name: item, exact: true }).click()
}
