import { mkdir, readFile, rm, writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import type { Locator } from '@playwright/test'
import {
  chat,
  expect,
  expectIdle,
  navbar,
  openFolder,
  openProject,
  startSession,
  strip,
  test
} from './projects'

// The browser itself logs each request that the API refuses.
test.use({ expectedErrors: /status of 422/ })

test('opens a repository, starts a session in it, and finds both again', async ({
  page,
  shell,
  repository
}) => {
  await page.goto('/')
  await expect(page.getByRole('button', { name: 'Project: Choose a project' })).toBeVisible()
  await openProject(page, shell, repository)

  await startSession(page, 'MIN 7', 'say Hello **there**')

  await expect(chat(page)).toContainText('say Hello **there**')
  await expect(chat(page).getByText('there', { exact: true })).toHaveCSS('font-weight', '600')
  await expectIdle(page, 'MIN-7')
  await expect(page.getByRole('textbox', { name: 'Message Claude' })).toBeFocused()
  const row = navbar(page)
    .getByRole('region', { name: 'app' })
    .getByRole('button', { name: /^MIN-7/ })
  await expect(row).toHaveAttribute('aria-current', 'page')

  await page.reload()
  await expect(row).toBeVisible()
  await expect(chat(page)).toContainText('Hello there')
})

test('refuses folders that are no project, and names that are taken', async ({
  page,
  shell,
  repository
}) => {
  await page.goto('/')
  await openFolder(page, shell, join(repository, '..'))
  await expect(page.getByText("isn't a Git repository.")).toBeVisible()
  const again = page.getByRole('button', { name: 'Choose Another Folder…' })
  await again.click() // Canceled, so the dialog stays as it was.
  await expect(page.getByText("isn't a Git repository.")).toBeVisible()
  shell.foldersToChoose.push(join(repository, 'src'))
  await again.click()
  await expect(page.getByText('src is inside app.')).toBeVisible()
  await page.getByRole('button', { name: 'Open app' }).click()
  await expect(page.getByRole('dialog')).toBeHidden()

  await page.getByRole('textbox', { name: 'Message Claude' }).fill('say hi')
  const name = page.getByRole('textbox', { name: 'Worktree name' })
  await name.fill('a/b')
  await page.getByRole('button', { name: 'Start session' }).click()
  await expect(page.getByText('Use a name without slashes.')).toBeVisible()
  await expect(name).toBeFocused()
  await name.fill('one')
  await page.getByRole('button', { name: 'Start session' }).click()
  await expect(page.getByRole('heading', { name: 'one' })).toBeVisible()

  await navbar(page).getByRole('button', { name: 'New session in app' }).click()
  await name.fill('ONE')
  await expect(page.getByText('one already exists in app.')).toBeVisible()
  await page.getByRole('button', { name: 'Open it' }).click()
  await expect(page.getByRole('heading', { name: 'one' })).toBeVisible()
})

test('canceling the folder picker changes nothing', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: /^Project:/ }).click()
  await page.getByRole('option', { name: 'Open Folder…' }).click()

  await expect(page.getByRole('option')).toHaveCount(0)
  await expect(page.getByRole('dialog')).toBeHidden()
  await expect(page.getByRole('button', { name: 'Project: Choose a project' })).toBeVisible()
})

test('the navbar follows a session that is not open', async ({ page, shell, repository }) => {
  await page.goto('/')
  await openProject(page, shell, repository)
  await startSession(page, 'first', 'ask')
  await expect(page.getByRole('heading', { name: 'Claude asks to run a command' })).toBeVisible()

  await navbar(page).getByRole('button', { name: 'New session', exact: true }).click()
  await startSession(page, 'second', 'hang')
  await expect(strip(page)).toContainText('Working')
  await expect(navbar(page).getByRole('button', { name: /^first Needs you/ })).toBeVisible()
  await expect(navbar(page).getByRole('button', { name: /^second Working/ })).toBeVisible()

  await strip(page).getByRole('button', { name: 'Stop' }).click()
  await expect(strip(page)).toContainText('Stopped')

  await navbar(page)
    .getByRole('button', { name: /^first/ })
    .click()
  await page.getByRole('button', { name: 'Allow once' }).click()
  await expect(chat(page)).toContainText('Done')
  await chat(page).getByRole('button', { name: 'Ran 1 command' }).click()
  await expect(chat(page).getByText('make', { exact: true })).toBeVisible()
})

test('the strip moves nothing when it appears, grows, and goes away', async ({
  page,
  shell,
  repository
}) => {
  await page.goto('/')
  await openProject(page, shell, repository)
  await startSession(page, 'first', 'say hi')
  await expectIdle(page, 'first')
  const box = async (locator: Locator) => (await locator.boundingBox())!
  const bottom = async (locator: Locator) => {
    const { y, height } = await box(locator)
    return y + height
  }
  const transcript = await box(chat(page))
  const end = await bottom(chat(page).getByText('hi', { exact: true }))

  await page.getByRole('textbox', { name: 'Message Claude' }).fill('ask me')
  await page.keyboard.press('Enter')
  const approval = strip(page).getByRole('group', { name: 'Claude asks' })
  await expect(approval).toBeVisible()
  expect(await box(chat(page))).toEqual(transcript)
  const last = chat(page).getByRole('button', { name: 'Running make' })
  expect(Math.abs((await bottom(last)) - end)).toBeLessThan(12)

  // What it covers can be scrolled to.
  await chat(page).hover({ position: { x: 100, y: 100 } })
  await page.mouse.wheel(0, 1000)
  await expect.poll(async () => (await bottom(last)) <= (await box(approval)).y).toBe(true)

  await page.getByRole('button', { name: 'Allow once' }).click()
  await expectIdle(page, 'first')
  expect(await box(chat(page))).toEqual(transcript)
  await expect(chat(page).getByText('Done')).toBeInViewport()
})

test('the transcript stays inside the round corners of the message box', async ({
  page,
  shell,
  repository
}) => {
  await page.goto('/')
  await openProject(page, shell, repository)
  const long = 'long '.repeat(60)
  await startSession(page, 'first', `say ${long}`)
  await expectIdle(page, 'first')
  const sides = (locator: Locator) =>
    locator.evaluate((element) => {
      const { left, right } = element.getBoundingClientRect()
      return { left, right, radius: parseFloat(getComputedStyle(element).borderRadius) }
    })
  const messageBox = strip(page).locator('form')
  const mine = chat(page).getByText(/^say long/)
  const answer = chat(page).getByText(/^long long/)

  for (const width of [1440, 960, 800]) {
    await page.setViewportSize({ width, height: 800 })
    const { left, right, radius } = await sides(messageBox)
    expect(radius).toBeGreaterThan(0)
    expect((await sides(answer)).left).toBeGreaterThanOrEqual(left + radius)
    expect((await sides(mine)).right).toBeLessThanOrEqual(right - radius)
  }
})

test('searches, renames, archives, and deletes sessions', async ({ page, shell, repository }) => {
  await page.goto('/')
  await openProject(page, shell, repository)
  await startSession(page, 'first', 'say porcupine')
  await expectIdle(page, 'first')
  await navbar(page).getByRole('button', { name: 'New session in app' }).click()
  await startSession(page, 'second', 'say hedgehog')
  await expectIdle(page, 'second')

  await page.keyboard.press('Meta+k')
  await page.keyboard.type('porcupine')
  await expect(page.getByRole('option')).toHaveCount(1)
  await page.keyboard.press('Enter')
  await expect(page.getByRole('heading', { name: 'first' })).toBeVisible()

  const menu = page.getByRole('button', { name: 'Session actions' })
  await menu.click()
  await page.getByRole('menuitem', { name: 'Rename session' }).click()
  await page.getByRole('textbox', { name: 'Session name' }).fill('Two words')
  await page.keyboard.press('Enter')
  await expect(navbar(page).getByRole('button', { name: /^Two words/ })).toBeVisible()

  await menu.click()
  await page.getByRole('menuitem', { name: 'Archive session' }).click()
  await expect(page.getByRole('heading', { name: 'second' })).toBeVisible()
  await expect(navbar(page).getByRole('button', { name: /^Two words/ })).toBeHidden()

  await menu.click()
  await page.getByRole('menuitem', { name: 'Delete session…' }).click()
  await page.getByRole('button', { name: 'Delete session' }).click()
  await expect(page.getByRole('button', { name: /^Project:/ })).toBeVisible()
  await expect(navbar(page).getByRole('button', { name: /^second/ })).toBeHidden()
  await page.reload()
  await expect(page.getByRole('button', { name: /^Project:/ })).toBeVisible()
  await expect(navbar(page).getByRole('button', { name: /^second/ })).toBeHidden()
  // Asked for last. The repository must not be gone before the answer is there.
  await expect(page.getByRole('button', { name: 'Source branch: main' })).toBeVisible()
})

test.describe('without Claude', () => {
  test.use({ agentInstalled: false, expectedErrors: /status of 422/ })

  test('says that Claude could not start', async ({ page, shell, repository }) => {
    await page.goto('/')
    await openProject(page, shell, repository)
    await startSession(page, 'first', 'say hi')

    const error = chat(page).getByRole('region', { name: 'Error' })
    await expect(error).toContainText('Claude Code was not found')
    await error.getByRole('button', { name: 'Details' }).click()
    await expect(error).toContainText('the test wants no agent')
    await expect(chat(page)).toContainText('Will be sent when Claude continues')
    await expect(strip(page).getByText('Stopped')).toBeVisible()
    await expect(strip(page).getByRole('button', { name: 'Send again' })).toBeHidden()
    const row = navbar(page).getByRole('button', { name: /^first Needs you/ })
    await expect(row).toContainText('Claude Code was not found')

    // The way to where the person can say where it is.
    await error.getByRole('button', { name: 'Open Settings' }).click()
    const settings = page.getByRole('dialog', { name: 'Settings' })
    const path = settings.getByRole('textbox', { name: /^Path to Claude Code/ })
    await path.fill('/gone/claude')
    await settings.getByRole('button', { name: 'Save' }).click()
    await expect(settings.getByRole('alert').first()).toHaveText(
      'There is no file at /gone/claude.'
    )
    await path.fill('/bin/sh')
    await settings.getByRole('button', { name: 'Save' }).click()
    await expect(settings.getByText('Saved.')).toBeVisible()
    expect(await readFile(shell.sandboxDefaults, 'utf8')).toMatch(/host_claude_path = .\/bin\/sh/)
    await page.keyboard.press('Escape')
    await expect(settings).toBeHidden()

    await error.getByRole('button', { name: 'Try again' }).click()
    await expect(error).toContainText('Claude Code was not found')
    await page.reload()
    await expect(error).toContainText('Claude Code was not found')
  })
})

test.describe('after a crash', () => {
  // The browser logs that the event stream broke off, and whatever else it was asking for.
  test.use({
    expectedErrors: /Failed to load resource|Could not connect to the server|access control checks/
  })

  test('goes on after the API crashed', async ({ page, shell, repository }) => {
    await page.goto('/')
    await openProject(page, shell, repository)
    await startSession(page, 'first', 'say hi')
    await expectIdle(page, 'first')
    await page.getByRole('textbox', { name: 'Message Claude' }).fill('say again')

    await shell.crashApi()
    await page.getByRole('button', { name: 'Try again' }).click()

    await expect(page.getByRole('textbox', { name: 'Message Claude' })).toHaveValue('say again')
    await page.getByRole('button', { name: 'Send message' }).click()
    await expect(chat(page)).toContainText('again')
    await expect(page.getByRole('textbox', { name: 'Message Claude' })).toHaveValue('')
    await expectIdle(page, 'first')

    // What was said before the crash is still there.
    await page.reload()
    for (const text of ['say hi', 'hi', 'say again', 'again']) {
      await expect(chat(page).getByText(text, { exact: true })).toBeVisible()
    }
  })
})

test('asks before it runs a sandbox that the repository brings', async ({
  page,
  shell,
  repository
}) => {
  const file = join(repository, '.minke', 'sandbox.toml')
  await rm(shell.sandboxDefaults) // Minke's own are a container.
  await mkdir(join(repository, '.minke'))
  await writeFile(file, 'image = "acme/app:3"\nsetup = ["make deps"]\nmemory = 1\n')
  await page.goto('/')
  await openProject(page, shell, repository)
  await expect(page.getByText('there is no setting "memory"')).toBeVisible()

  await writeFile(file, 'setup = ["make deps"]\n')
  await page.getByRole('button', { name: 'Check again' }).click()
  const question = page.getByRole('region', { name: "Run this project's sandbox?" })
  await expect(question).toContainText('minke-docker-agent') // The default.
  await expect(question).toContainText('make deps')
  await question.getByRole('button', { name: 'Approve' }).click()
  await expect(question).toBeHidden()
  await expect(page.getByText('Claude works in a container.')).toBeVisible()

  // Taking the sandbox away is asked about too.
  await writeFile(file, 'runtime = "host"\n')
  await page.reload()
  await openProject(page, shell, repository)
  const without = page.getByRole('region', { name: 'Work without a sandbox?' })
  await expect(without).toContainText('all of your files')
  await without.getByRole('button', { name: 'Approve' }).click()
  await expect(page.getByText('Claude works on this computer, without a sandbox.')).toBeVisible()
})

test('the first session of all can choose its model', async ({ page, shell, repository }) => {
  await page.goto('/')
  await openProject(page, shell, repository)
  const model = (name: string) => page.getByRole('button', { name: `Model: ${name}`, exact: true })
  await model('Default model').click()
  await page.getByRole('menuitemradio', { name: 'Large' }).click()
  await model('Large').click()
  await page.getByRole('menuitem', { name: /^Effort/ }).click()
  await page.getByRole('menuitemradio', { name: 'Extra high' }).click()
  await startSession(page, 'first', 'say Hello')
  await expectIdle(page, 'first')
  await page.reload()

  await model('Large, effort: Extra high').click()
  await page.getByRole('menuitemradio', { name: 'Default model' }).click()
  await expect(model('Default model, effort: Extra high')).toBeVisible()

  // The effort can be left to the model again.
  await model('Default model, effort: Extra high').click()
  await page.getByRole('menuitem', { name: 'Effort Extra high' }).click()
  await page.getByRole('menuitemradio', { name: 'Default', exact: true }).click()
  await model('Default model').click()
  await page.getByRole('menuitem', { name: 'Effort Default' }).click()
  await page.getByRole('menuitemradio', { name: 'Extra high' }).click()

  // Older ones are a menu further. This one knows no effort.
  await model('Default model, effort: Extra high').click()
  await expect(page.getByRole('menuitemradio', { name: 'Old' })).toBeHidden()
  await page.getByRole('menuitem', { name: 'More models' }).hover()
  await page.getByRole('menuitemradio', { name: 'Old' }).click()
  await model('Old').click()
  await expect(page.getByRole('menuitem', { name: /^Effort/ })).toBeHidden()
  await expect(page.getByRole('menuitem', { name: 'More models Old' })).toBeVisible()
  await page.keyboard.press('End')
  await page.keyboard.press('ArrowRight')
  await expect(page.getByRole('menuitemradio', { name: 'Old' })).toBeFocused()
})
