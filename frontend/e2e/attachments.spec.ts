import { mkdir, writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import type { Page } from '@playwright/test'
import { chat, expect, expectIdle, openProject, startedWith, test } from './projects'

// Files that go with a message: attached, copied by the real API, and shown again.

/** The files, as a browser hands them over when they are dropped or pasted. */
async function hand(
  page: Page,
  how: 'drop' | 'paste' | 'dragover',
  on: string,
  names: string[],
  width = 60
) {
  await page.evaluate(
    async ([how, on, names, width]) => {
      const data = new DataTransfer()
      for (const name of names) {
        const canvas = Object.assign(document.createElement('canvas'), { width, height: 40 })
        canvas.getContext('2d')!.fillRect(0, 0, 30, 40)
        const isPicture = name.endsWith('.png')
        const picture = await new Promise<Blob | null>((done) => canvas.toBlob(done, 'image/png'))
        data.items.add(
          new File([isPicture ? picture! : 'a,b'], name, { type: isPicture ? 'image/png' : '' })
        )
      }
      const options = { bubbles: true, cancelable: true }
      const event =
        how === 'paste'
          ? new ClipboardEvent(how, { ...options, clipboardData: data })
          : new DragEvent(how, { ...options, dataTransfer: data })
      document.querySelector(on)!.dispatchEvent(event)
    },
    [how, on, names, width] as const
  )
}

/** The bytes of a PNG. */
async function picture(page: Page, width: number): Promise<Buffer> {
  const bytes = await page.evaluate(async (width) => {
    const canvas = Object.assign(document.createElement('canvas'), { width, height: 40 })
    canvas.getContext('2d')!.fillRect(0, 0, 30, 40)
    const made = await new Promise<Blob | null>((done) => canvas.toBlob(done, 'image/png'))
    return [...new Uint8Array(await made!.arrayBuffer())]
  }, width)
  return Buffer.from(bytes)
}

const waiting = (page: Page) => page.getByRole('list', { name: 'Files to send' })
const send = (page: Page) => page.getByRole('button', { name: 'Send message' })
const drawn = (page: Page, name: string) =>
  expect(chat(page).getByRole('img', { name })).toHaveJSProperty('naturalWidth', 60)

test('a session starts with files, which are there after a reload', async ({
  page,
  shell,
  repository
}) => {
  await page.goto('/')
  await openProject(page, shell, repository)
  await page.getByRole('textbox', { name: 'Worktree name' }).fill('first')
  await hand(page, 'drop', 'main', ['chart.png', 'table.csv'])
  await expect(waiting(page).getByRole('listitem')).toHaveCount(2)
  await page.getByRole('button', { name: 'Start session' }).click()

  await expect(page.getByRole('heading', { name: 'first' })).toBeVisible()
  await expectIdle(page, 'first')
  await drawn(page, 'chart.png')
  await expect(chat(page)).toContainText('Got 2 files')
  await expect(chat(page).getByText('table.csv')).toBeVisible()
  await expect(waiting(page)).toBeHidden()

  await page.reload()
  await drawn(page, 'chart.png')
})

test('files are picked, pasted, taken out, and dropped', async ({ page, shell, repository }) => {
  await startedWith(page, shell, repository, 'say Hello')
  await expectIdle(page, 'first')
  await expect(send(page)).toBeDisabled()
  await expect(page.getByRole('button', { name: 'Attach files' })).toHaveText('Attach')
  await page.locator('input[type=file]').setInputFiles({
    name: 'notes.txt',
    mimeType: 'text/plain',
    buffer: Buffer.from('x')
  })
  await hand(page, 'paste', 'textarea', ['image.png'])
  await hand(page, 'paste', 'textarea', ['image.png'])
  await expect(waiting(page).getByRole('listitem')).toHaveText([
    'notes.txt',
    'Pasted image.png',
    'Pasted image 2.png'
  ])
  await page.getByRole('button', { name: 'Remove notes.txt' }).click()
  await expect(page.getByRole('textbox', { name: 'Message Claude' })).toBeFocused()

  await hand(page, 'dragover', 'main', ['x'])
  await expect(page.getByText('Drop to attach')).toBeVisible()
  await hand(page, 'drop', 'main', ['dropped.png'])
  await expect(page.getByText('Drop to attach')).toBeHidden()
  await hand(page, 'drop', 'nav', ['elsewhere.png'])
  await expect(waiting(page).getByRole('listitem')).toHaveCount(3)

  // Only files, without a word.
  await send(page).click()
  await drawn(page, 'dropped.png')
  await drawn(page, 'Pasted image 2.png')
  await expect(chat(page).getByRole('img')).toHaveCount(3)
})

test('a file can still be taken out after Start', async ({ page, shell, repository }) => {
  await page.goto('/')
  await openProject(page, shell, repository)
  await page.getByRole('textbox', { name: 'Worktree name' }).fill('first')
  await hand(page, 'drop', 'main', ['one.csv', 'two.csv', 'three.csv'])
  let copyTwo = () => {}
  const held = new Promise<void>((done) => (copyTwo = done))
  await page.route(/attachments\/.*name=two.csv/, async (route) => {
    await held
    await route.continue()
  })
  await page.getByRole('button', { name: 'Start session' }).click()
  await expect(page.getByRole('heading', { name: 'first' })).toBeVisible()
  await page.getByRole('button', { name: 'Remove one.csv' }).click()
  await page.getByRole('button', { name: 'Remove three.csv' }).click()
  copyTwo()
  await expect(chat(page)).toContainText('Got 1 files')
  await expect(chat(page).getByText('two.csv')).toBeVisible()
  await expect(chat(page).getByText('one.csv')).toBeHidden()
})

test('dragging a tab is no attachment', async ({ page }) => {
  await page.goto('/?sample')
  await page.evaluate(() => {
    const data = new DataTransfer()
    data.setData('text/plain', 'Files')
    const main = document.querySelector('main')!
    main.dispatchEvent(new DragEvent('dragover', { bubbles: true, dataTransfer: data }))
  })
  await expect(page.getByText('Drop to attach')).toBeHidden()
})

test('more than six pictures fold', async ({ page, shell, repository }) => {
  await startedWith(page, shell, repository, 'say Hello')
  await expectIdle(page, 'first')
  await hand(
    page,
    'drop',
    'main',
    Array.from({ length: 8 }, (_, n) => `${n + 1}.png`)
  )
  await send(page).click()
  await page.getByRole('button', { name: 'Show 3 more pictures' }).click()
  await expect(
    chat(page)
      .getByRole('listitem')
      .filter({ has: page.getByRole('img') })
  ).toHaveCount(8)
  await drawn(page, '8.png')
})

test.describe('when a picture is gone', () => {
  test.use({ expectedErrors: /status of 404/ })

  test('the chat says so in its place', async ({ page, shell, repository }) => {
    await startedWith(page, shell, repository, 'say Look: ![The chart](chart.png)')
    await expectIdle(page, 'first')
    const gone = chat(page).getByRole('button', { name: 'The chart' })
    await expect(gone).toContainText('No longer there')
    await gone.click()
    await expect(page.getByRole('complementary')).toContainText('This file is not in the worktree.')
  })
})

test.describe('when copying fails', () => {
  test.use({ expectedErrors: /Failed to load resource|access control|status of 500/ })

  test('Send waits until the file is copied after all', async ({ page, shell, repository }) => {
    await startedWith(page, shell, repository, 'say Hello')
    await expectIdle(page, 'first')
    const route = '**/attachments/*'
    await page.route(route, (request) => request.abort())
    await hand(page, 'drop', 'main', ['chart.png'])
    await expect(waiting(page)).toContainText('not copied')
    await page.getByRole('textbox', { name: 'Message Claude' }).fill('say Look')
    await page.keyboard.press('Enter')
    await expect(page.getByRole('textbox', { name: 'Message Claude' })).toHaveValue('say Look')

    // Another session has a message box of its own.
    await page.getByRole('button', { name: 'New session', exact: true }).click()
    await expect(waiting(page)).toBeHidden()
    await page.goBack()
    await page.unroute(route)
    await page.getByRole('button', { name: 'Try again to copy chart.png' }).click()
    await expect(waiting(page)).not.toContainText('not copied')
    await send(page).click()
    await drawn(page, 'chart.png')
  })
})

test('Claude shows pictures, and they open beside the chat', async ({
  page,
  shell,
  repository
}) => {
  const web: string[] = []
  page.on('request', (request) => {
    if (request.url().includes('example.com')) web.push(request.url())
  })
  await startedWith(page, shell, repository, 'say Hello')
  await expectIdle(page, 'first')
  await hand(page, 'drop', 'main', ['mine.png', 'table.csv'])
  await send(page).click()
  await drawn(page, 'mine.png')

  const shots = join(repository, '.minke', 'worktrees', 'first', 'shots')
  await mkdir(shots)
  await writeFile(join(shots, 'dark.png'), await picture(page, 60))
  await writeFile(join(shots, 'light.png'), await picture(page, 60))
  await page
    .getByRole('textbox', { name: 'Message Claude' })
    .fill(
      'say Both: ![Dark theme](shots/dark.png) ![Light theme](shots/light.png) ' +
        'and ![Web](https://example.com/a.png)'
    )
  await page.keyboard.press('Enter')
  await drawn(page, 'Dark theme')
  await drawn(page, 'Light theme')
  await expect(chat(page).getByRole('img', { name: 'Web' })).toHaveCount(0)

  // The arrows go through all pictures of the chat, with the keyboard too.
  await chat(page).getByRole('button', { name: 'Light theme' }).click()
  const tab = (name: string) => page.getByRole('tab', { name })
  const large = (name: string) => page.getByRole('complementary').getByRole('img', { name })
  await expect(tab('light.png')).toBeFocused()
  await expect(large('light.png')).toHaveJSProperty('naturalWidth', 60)
  await page.getByRole('button', { name: 'Previous picture' }).click()
  await expect(large('dark.png')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Previous picture' })).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(large('mine.png')).toHaveJSProperty('naturalWidth', 60)
  await expect(page.getByRole('button', { name: 'Previous picture' })).toBeDisabled()
  await expect(page.getByRole('button', { name: 'Next picture' })).toBeFocused()
  await expect(page.getByRole('tab')).toHaveCount(1)
  await page.getByRole('radio', { name: 'Full size' }).click()
  await expect(page.getByRole('radio', { name: 'Full size' })).toBeChecked()

  // Other files open too, and Finder shows the copy.
  await chat(page).getByRole('button', { name: 'table.csv' }).click()
  await expect(page.getByRole('complementary')).toContainText('a,b')
  await page.getByRole('button', { name: 'File actions' }).click()
  await page.getByRole('menuitem', { name: 'Show in Finder' }).click()
  await expect
    .poll(() => shell.opened)
    .toEqual([{ path: expect.stringMatching(/\/attachments\/[0-9a-f-]+\/table\.csv$/) }])
  expect(web).toEqual([])
})

test('a picture in the worktree is shown as it is now', async ({ page, shell, repository }) => {
  await startedWith(page, shell, repository, 'say See [the chart](chart.png)')
  await expectIdle(page, 'first')
  await chat(page).getByRole('link', { name: 'the chart' }).click()
  const beside = page.getByRole('complementary')
  await expect(beside).toContainText('This file is not in the worktree.')

  const chart = join(repository, '.minke', 'worktrees', 'first', 'chart.png')
  await writeFile(chart, await picture(page, 60))
  await expect(beside.getByRole('img')).toHaveJSProperty('naturalWidth', 60)
  await writeFile(chart, await picture(page, 90))
  await expect(beside.getByRole('img')).toHaveJSProperty('naturalWidth', 90)
})

test('a picture wider than the chat is scaled to a message', async ({
  page,
  shell,
  repository
}) => {
  await startedWith(page, shell, repository, 'say Hello')
  await expectIdle(page, 'first')
  await hand(page, 'drop', 'main', ['wide.png'], 3000)
  await send(page).click()
  const wide = chat(page).getByRole('img', { name: 'wide.png' })
  await expect(wide).toHaveJSProperty('naturalWidth', 3000)

  const width = await wide.evaluate((img) => img.getBoundingClientRect().width)
  expect(width).toBeLessThanOrEqual(560)
  const scroller = await chat(page).evaluate((el) => {
    for (let node: Element | null = el; node; node = node.parentElement)
      if (node.scrollWidth > node.clientWidth) return node.tagName
    return null
  })
  expect(scroller).toBeNull()
})
