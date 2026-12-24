import { execFileSync } from 'node:child_process'
import { existsSync, readFileSync } from 'node:fs'
import { writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import {
  addOrigin,
  button,
  choose,
  comeBack,
  commitFile,
  git,
  openWindow,
  sidebar,
  start,
  subjects
} from './branches'
import { chat, expect, navbar, strip, test } from './projects'

// Changing commits that are there already, and moving a branch onto its source.

test.use({ expectedErrors: /status of 409/ })

test('squashes, moves, and drops commits by dragging and by menu', async ({
  page,
  shell,
  repository
}) => {
  test.slow() // Every step runs Git a dozen times.
  const folder = await start(page, shell, repository)
  for (const name of ['One', 'Two', 'Three', 'Four'])
    await commitFile(folder, name, `${name}\n`, name)
  await writeFile(join(folder, 'One'), 'edited\n')
  await openWindow(page, 'Branch')
  const row = (name: string) => button(page, name)
  const list = () => subjects(folder, 'first')
  // Git has it before the window does, and until then the window takes no other step.
  const done = (what: string) => expect(button(page, `Undo ${what}`)).toBeVisible()

  await row('Four').dragTo(row('Two'))
  await expect.poll(list).toEqual(['Three', 'Two', 'One'])
  expect(git(folder, 'log', '-1', '--format=%b', 'first~1')).toBe('- Four')
  await button(page, 'Undo squash').click()
  await expect.poll(list).toEqual(['Four', 'Three', 'Two', 'One'])
  // Only now does the window have it too, and the rows have moved.
  await expect(row('Four')).toBeVisible()

  await row('One').dragTo(row('Four'), { targetPosition: { x: 60, y: 3 } })
  await expect.poll(list).toEqual(['One', 'Four', 'Three', 'Two'])
  await done('move')
  await choose(page, 'One', 'Move down')
  await expect.poll(list).toEqual(['Four', 'One', 'Three', 'Two'])
  await done('move')
  // It can go on from there.
  await expect(sidebar(page).getByRole('button', { name: 'Change One' })).toBeFocused()

  await choose(page, 'Three', 'Edit message')
  await sidebar(page).getByRole('textbox', { name: 'Message of this commit' }).fill('Drei')
  await page.keyboard.press('Enter')
  await expect.poll(list).toEqual(['Four', 'One', 'Drei', 'Two'])
  await done('new message')

  await sidebar(page).getByRole('group', { name: 'Uncommitted changes' }).dragTo(row('One'))
  await expect.poll(() => git(folder, 'show', 'first~1:One')).toBe('edited')
  await expect.poll(list).toEqual(['Four', 'One', 'Drei', 'Two'])
  await done('fold')
  expect(git(folder, 'status', '--porcelain')).toBe('')

  await choose(page, 'Two', 'Drop commit')
  await expect.poll(list).toEqual(['Four', 'One', 'Drei'])
  expect(existsSync(join(folder, 'Two'))).toBe(false)
  await button(page, 'Undo drop').click()
  await expect.poll(list).toEqual(['Four', 'One', 'Drei', 'Two'])
  await expect(row('Two')).toBeVisible()
  expect(existsSync(join(folder, 'Two'))).toBe(true)

  await choose(page, 'Four', 'Uncommit')
  await expect.poll(list).toEqual(['One', 'Drei', 'Two'])
  await expect(sidebar(page)).toContainText('1 file changed')
})

test('rebases on what is new, and onto another branch', async ({ page, shell, repository }) => {
  const origin = addOrigin(repository)
  git(repository, 'branch', 'release')
  const folder = await start(page, shell, repository)
  await commitFile(folder, 'mine', 'mine\n', 'Mine')
  await openWindow(page, 'Branch')
  await button(page, 'Push').click()
  await expect(sidebar(page).getByRole('list', { name: 'Commits on origin' })).toBeVisible()

  const colleague = join(repository, '..', 'colleague')
  execFileSync('git', ['clone', '-q', origin, colleague])
  git(colleague, 'config', 'user.name', 'Priya')
  git(colleague, 'config', 'user.email', 'priya@example.com')
  await commitFile(colleague, 'theirs', 'theirs\n', 'Fix paging')
  git(colleague, 'push', '-q')
  git(repository, 'fetch', '-q')
  await comeBack(page)

  const source = sidebar(page).getByRole('region', { name: 'Source branch' })
  await source.getByRole('button', { name: 'main 1 new commit' }).click()
  await expect(source).toContainText('Fix paging')
  await expect(source).toContainText('Priya')
  await source.getByRole('button', { name: 'Rebase' }).click()
  await expect(source).not.toContainText('new commit')
  await expect(sidebar(page)).toContainText(
    'Origin has an older version of 1 commit, replaced by the next push'
  )
  await expect(navbar(page).getByRole('button', { name: /^first/ })).toContainText('Rebased')
  expect(existsSync(join(folder, 'theirs'))).toBe(true)

  await button(page, 'Undo rebase').click()
  await expect(source).toContainText('1 new commit')
  await expect(button(page, 'Undo rebase')).toBeHidden()

  await sidebar(page)
    .getByRole('button', { name: /^Source branch/ })
    .click()
  await expect(page.getByText('Move this branch onto')).toBeVisible()
  await expect(page.getByRole('option', { name: 'first' })).toBeHidden()
  await page.keyboard.type('rel')
  await page.keyboard.press('Enter')
  await expect(sidebar(page)).toContainText('first → release')
  await expect(source).toContainText('release')
})

/** The branch and main change the same line, and something is not committed. */
async function conflict(folder: string, repository: string) {
  await commitFile(folder, 'deliver.ts', 'ours\n', 'Ours')
  await writeFile(join(folder, 'notes.txt'), 'mine\n')
  await commitFile(repository, 'deliver.ts', 'main\n', 'Main goes on')
}

test('Claude resolves a conflict, and the rebase goes on', async ({ page, shell, repository }) => {
  const folder = await start(page, shell, repository)
  await conflict(folder, repository)
  await openWindow(page, 'Branch')
  await button(page, 'Rebase').click()

  await expect(strip(page)).toContainText('Rebase paused by a conflict in 1 file')
  await expect(navbar(page).getByRole('button', { name: /^first/ })).toContainText('Rebase paused')
  await expect(sidebar(page)).toContainText('Until it finishes, your branch is unchanged.')
  await expect(sidebar(page)).toContainText('Conflicts with main in deliver.ts.')
  await button(page, 'Show conflict').click()
  await expect(sidebar(page)).toContainText('<<<<<<<')
  expect(existsSync(join(folder, 'notes.txt'))).toBe(false)

  await strip(page).getByRole('button', { name: 'Ask Claude to resolve' }).click()
  await expect(chat(page)).toContainText('Leave the rebase itself to me.')
  await expect(strip(page)).toContainText('Conflict resolved, rebase paused')
  await strip(page).getByRole('button', { name: 'Continue rebase' }).click()
  await expect(strip(page)).toContainText('1 file changed')
  expect(subjects(folder, 'first')).toEqual(['Ours'])
  expect(readFileSync(join(folder, 'deliver.ts'), 'utf8')).toBe('main\nours\n')
  expect(git(folder, 'status', '--porcelain')).toBe('?? notes.txt')
})

test('canceling a rebase gives everything back', async ({ page, shell, repository }) => {
  const folder = await start(page, shell, repository)
  await conflict(folder, repository)
  const before = git(folder, 'rev-parse', 'HEAD')
  await openWindow(page, 'Branch')
  await button(page, 'Rebase').click()
  await button(page, 'Cancel rebase').press('Enter')

  await expect(button(page, 'Rebase')).toBeFocused()
  await expect(strip(page)).toContainText('1 file changed')
  expect(git(folder, 'rev-parse', 'HEAD')).toBe(before)
  expect(git(folder, 'branch', '--show-current')).toBe('first')
  expect(readFileSync(join(folder, 'deliver.ts'), 'utf8')).toBe('ours\n')
  expect(readFileSync(join(folder, 'notes.txt'), 'utf8')).toBe('mine\n')
})
