import type { Page } from '@playwright/test'
import { execFileSync } from 'node:child_process'
import { mkdir, mkdtemp, realpath, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import type { Shell } from './shell'
import { expect, test as base } from './test'

// For tests with the real API and real repositories. Only Claude is scripted.

export { expect }

export const test = base.extend<{ repository: string }>({
  /** The folder of a Git repository called "app", with one commit and a folder "src". */
  // eslint-disable-next-line no-empty-pattern -- Playwright insists on a pattern
  repository: async ({}, use) => {
    const parent = await realpath(await mkdtemp(join(tmpdir(), 'minke-repo-')))
    const folder = join(parent, 'app')
    await mkdir(join(folder, 'src'), { recursive: true })
    const git = (...args: string[]) => execFileSync('git', ['-C', folder, ...args])
    git('init', '-q')
    git(
      ...[
        '-c',
        'user.name=Test',
        '-c',
        'user.email=test@example.com',
        '-c',
        'commit.gpgsign=false'
      ],
      ...['commit', '-q', '--allow-empty', '-m', 'first']
    )
    await use(folder)
    await rm(parent, { recursive: true, force: true })
  }
})

export const navbar = (page: Page) => page.getByRole('navigation', { name: 'Sessions' })
export const chat = (page: Page) => page.getByRole('main', { name: 'Conversation' })
export const strip = (page: Page) => page.getByRole('contentinfo')

/** Waits until Claude has nothing to do in the session, which is open. Then there is no strip. */
export async function expectIdle(page: Page, title: string) {
  const row = navbar(page).getByRole('button', { name: new RegExp(`^${title}`) })
  await expect(row).toContainText('Idle')
  await expect(strip(page)).not.toContainText(/Idle|Stopped|Working|Loading/)
}

export async function openFolder(page: Page, shell: Shell, path: string) {
  shell.foldersToChoose.push(path)
  await page.getByRole('button', { name: /^Project:/ }).click()
  await page.getByRole('option', { name: 'Open Folder…' }).click()
}

export async function openProject(page: Page, shell: Shell, repository: string) {
  await openFolder(page, shell, repository)
  await expect(page.getByRole('dialog')).toBeHidden()
  await expect(page.getByRole('button', { name: 'Project: app' })).toBeVisible()
}

/** From the new-session screen, with a project chosen. */
export async function startSession(page: Page, name: string, message: string) {
  await page.getByRole('textbox', { name: 'Session name' }).fill(name)
  await page.keyboard.press('Enter')
  await page.keyboard.type(message)
  await page.keyboard.press('Enter')
  await expect(page.getByRole('heading', { name: name.replace(' ', '-') })).toBeVisible()
}

/** Opens the repository, and starts a session called "first" with the message. */
export async function startedWith(page: Page, shell: Shell, repository: string, message: string) {
  await page.goto('/')
  await openProject(page, shell, repository)
  await startSession(page, 'first', message)
  return { chat: chat(page), strip: strip(page), navbar: navbar(page) }
}
