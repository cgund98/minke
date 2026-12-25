import { mkdir, readFile, rm, writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import { expect, openProject, test } from './projects'

// A project's .minke/sandbox.toml, changed in Settings.

test.use({ expectedErrors: /status of 4(09|22)/ })

test('makes the sandbox file, changes it, and says what is wrong', async ({
  page,
  shell,
  repository
}) => {
  const file = join(repository, '.minke', 'sandbox.toml')
  await rm(shell.sandboxDefaults)
  await page.goto('/')
  await openProject(page, shell, repository)
  await expect(page.getByText('Claude works in a container.')).toBeVisible() // Without being told.
  await page.getByRole('button', { name: 'Settings' }).click()
  const settings = page.getByRole('dialog', { name: 'Settings' })
  await settings.getByRole('tab', { name: 'app' }).click()

  const image = settings.getByRole('textbox', { name: /^Image/ })
  await expect(image).toHaveAttribute('placeholder', /minke-docker-agent/)

  await settings.getByRole('spinbutton', { name: /^Memory/ }).fill('100')
  await settings.getByRole('button', { name: 'Add command' }).click()
  await page.keyboard.type('make deps')
  await settings.getByRole('button', { name: 'Add variable' }).click()
  await page.keyboard.type('MODE')
  await page.keyboard.press('Tab')
  await page.keyboard.type('dev')
  await settings.getByRole('button', { name: 'Save' }).click()
  await expect(settings.getByRole('alert')).toContainText('memory_mb has to be between')

  await settings.getByRole('spinbutton', { name: /^Memory/ }).fill('2048')
  await settings.getByRole('button', { name: 'Save' }).click()
  await expect(settings.getByText('Saved.')).toBeVisible()
  const text = await readFile(file, 'utf8')
  for (const line of ['memory_mb = 2048', "setup = ['make deps']", "MODE = 'dev'"])
    expect(text).toContain(line)

  await settings.getByRole('combobox', { name: /^New sessions work in/ }).click()
  await page.getByRole('option', { name: 'Host' }).click()
  await expect(image).toBeHidden()
  await settings.getByRole('button', { name: 'Save' }).click()
  await expect(settings.getByText('Saved.')).toBeVisible()
  expect(await readFile(file, 'utf8')).toMatch(/runtime = ['"]host['"]/)
  expect(await readFile(file, 'utf8')).toContain('memory_mb = 2048')

  // The screen below knows.
  await page.keyboard.press('Escape')
  await expect(settings).toBeHidden()
  await expect(page.getByText('Claude works on this computer, without a sandbox.')).toBeVisible()
})

test('neither overwrites an edit from outside, nor forgets what was typed', async ({
  page,
  shell,
  repository
}) => {
  const file = join(repository, '.minke', 'sandbox.toml')
  await rm(shell.sandboxDefaults)
  await mkdir(join(repository, '.minke'))
  await writeFile(file, '# Ours\ncpus = 1\n')
  await page.goto('/')
  await openProject(page, shell, repository)
  await page.getByRole('button', { name: 'Settings' }).click()
  const settings = page.getByRole('dialog', { name: 'Settings' })
  await settings.getByRole('tab', { name: 'app' }).click()
  await settings.getByRole('button', { name: 'Approve' }).click()
  const image = settings.getByRole('textbox', { name: /^Image/ })
  await image.fill('acme/app:1')

  // Leaving asks first.
  await page.keyboard.press('Escape')
  const question = page.getByRole('alertdialog', { name: 'Discard your changes?' })
  await question.getByRole('button', { name: 'Keep editing' }).click()
  await expect(image).toHaveValue('acme/app:1')

  await writeFile(file, '# Ours\nimage = "acme/other:2"\n')
  await settings.getByRole('button', { name: 'Save' }).click()
  await expect(settings.getByRole('alert')).toContainText('has changed since')
  expect(await readFile(file, 'utf8')).toContain('acme/other:2')
  await settings.getByRole('button', { name: /^Discard mine/ }).click()
  await expect(settings.getByRole('button', { name: 'Approve' })).toBeVisible()
})

test('the defaults count for every project that says nothing else', async ({
  page,
  shell,
  repository
}) => {
  await page.goto('/')
  await openProject(page, shell, repository)
  await expect(page.getByText('Claude works on this computer, without a sandbox.')).toBeVisible()
  await page.getByRole('button', { name: 'Settings' }).click()
  const settings = page.getByRole('dialog', { name: 'Settings' })
  await settings.getByRole('tab', { name: 'app' }).click()
  const place = settings.getByRole('combobox', { name: /^New sessions work in/ })
  await expect(place).toContainText('Default: Host')

  await settings.getByRole('tab', { name: 'Sandbox' }).click()
  await expect(place).toContainText('Host')
  await place.click()
  await page.getByRole('option', { name: 'Container' }).click()
  await settings.getByRole('spinbutton', { name: /^Memory/ }).fill('8192')
  await settings.getByRole('button', { name: 'Save' }).click()
  await expect(settings.getByText('Saved.')).toBeVisible()
  expect(await readFile(shell.sandboxDefaults, 'utf8')).toBe('memory_mb = 8192\n')

  await settings.getByRole('tab', { name: 'app' }).click()
  await expect(place).toContainText('Default: Container')
  await expect(settings.getByRole('spinbutton', { name: /^Memory/ })).toHaveAttribute(
    'placeholder',
    '8192'
  )
  await page.keyboard.press('Escape')
  await expect(page.getByText('Claude works in a container.')).toBeVisible()
})

test('a path to Claude Code is saved, and one that leads nowhere says so in view', async ({
  page,
  shell
}) => {
  await page.goto('/#/settings/Sandbox')
  const settings = page.getByRole('dialog', { name: 'Settings' })
  const path = settings.getByRole('textbox', { name: /^Path to Claude Code/ })
  await path.fill('/nowhere/claude')
  await settings.getByRole('button', { name: 'Save' }).click()
  const problem = settings.getByText(/no file at \/nowhere\/claude/)
  // Not behind the bar with Save, which stays at the bottom.
  const bar = await settings.getByRole('button', { name: 'Save' }).boundingBox()
  await expect
    .poll(async () => {
      const box = await problem.boundingBox()
      return box && bar && box.y + box.height < bar.y
    })
    .toBe(true)
  await expect(path).toHaveValue('/nowhere/claude')
  expect(await readFile(shell.sandboxDefaults, 'utf8')).not.toContain('nowhere')

  await path.fill('/bin/sh')
  await settings.getByRole('button', { name: 'Save' }).click()
  await expect(settings.getByText('Saved.')).toBeVisible()
  await expect(problem).toBeHidden()
  expect(await readFile(shell.sandboxDefaults, 'utf8')).toMatch(
    /host_claude_path = ['"]\/bin\/sh['"]/
  )
})

test('a VM cannot be chosen where none can run, and the reason is there', async ({
  page,
  shell,
  repository
}) => {
  await page.goto('/')
  await openProject(page, shell, repository)
  await page.getByRole('button', { name: 'Settings' }).click()
  const settings = page.getByRole('dialog', { name: 'Settings' })
  await settings.getByRole('tab', { name: 'Sandbox' }).click()
  await expect(settings.getByText(/There can be no VM now: .+/)).toBeVisible()
  await settings.getByRole('combobox', { name: /^New sessions work in/ }).click()
  await expect(page.getByRole('option', { name: 'MicroVM' })).toHaveAttribute(
    'aria-disabled',
    'true'
  )
  await page.keyboard.press('Escape')
  await settings.getByRole('button', { name: 'Close' }).click()
  await expect(settings).toBeHidden()

  // A file can still ask for one. Then the new-session screen says it before the first message.
  await writeFile(shell.sandboxDefaults, 'runtime = "microvm"\n')
  await page.reload()
  await openProject(page, shell, repository)
  await expect(page.getByText('Claude works in a VM')).toBeVisible()
  await expect(page.getByText(/That cannot start now: .+/)).toBeVisible()
})

test('an image file for VMs is missing until it was built', async ({ page, shell, repository }) => {
  await page.goto('/')
  await openProject(page, shell, repository)
  await mkdir(join(repository, '.minke'), { recursive: true })
  await writeFile(
    join(repository, '.minke', 'sandbox.toml'),
    'runtime = "microvm"\nimage_archive = ".minke/images/mine.tar"\n'
  )
  await page.reload()
  await openProject(page, shell, repository)
  await expect(page.getByText('.minke/images/mine.tar')).toBeVisible()
  await page.getByRole('button', { name: 'Approve' }).click()
  await expect(
    page.getByText(/there is no image at .+mine\.tar\. Build it with: docker/)
  ).toBeVisible()

  await page.getByRole('button', { name: 'Settings' }).click()
  const settings = page.getByRole('dialog', { name: 'Settings' })
  await settings.getByRole('tab', { name: 'app' }).click()
  const file = settings.getByRole('textbox', { name: /^Image file/ })
  await expect(file).toHaveValue('.minke/images/mine.tar')
  await expect(settings.getByRole('button', { name: /build command/ })).toBeVisible()
  await file.fill('')
  await settings.getByRole('button', { name: 'Save' }).click()
  await expect(settings.getByText('Saved.')).toBeVisible()
  await settings.getByRole('button', { name: 'Close' }).click()
  await expect(page.getByText('Claude works in a VM')).toBeVisible()
})
