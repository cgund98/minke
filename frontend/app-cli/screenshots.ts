// Takes the pictures of the README and the book, from the sample data:
//
//   scripts/app up && scripts/app run frontend/app-cli/screenshots.ts
//
// The sample data also shows what is not built, or works differently. So show here only what the
// real app does too. The Environment window is one that differs: it promises a limited network.
import type { Page } from '@playwright/test'
import { mkdir, writeFile } from 'node:fs/promises'
import { fileURLToPath } from 'node:url'
import type { Palette } from '../src/state/theme.svelte.ts'
import type { App } from './script.ts'

const FOLDER = fileURLToPath(new URL('../../docs/images/', import.meta.url))
const SIZE = { width: 1440, height: 900 }
/** Named again, because Node cannot load the list: it is in a file with runes. */
const PALETTES: Palette[] = ['Umber', 'Deep water', 'Graphite', 'Krill', 'Fog', 'Countershade']

export default async function ({ page }: App): Promise<void> {
  const before = page.viewportSize()!
  await mkdir(FOLDER, { recursive: true })
  await page.setViewportSize(SIZE)
  try {
    await showBranchAndTerminal(page, 'Umber')
    await save(page, 'session-dark')
    await showBranchAndTerminal(page, 'Fog')
    await save(page, 'session-light')

    await showBranch(page, 'Umber')
    await save(page, 'commit')

    await open(page, 'harbor-api/HAR-138', 'Umber')
    await page.getByRole('button', { name: 'View feedback' }).click()
    await page.getByRole('button', { name: 'Send 2 to Claude' }).waitFor()
    await save(page, 'code-review')

    await savePalettes(page)
  } finally {
    await page.setViewportSize(before)
    await page.goto('/')
    await page.evaluate(() => localStorage.removeItem('minke.palette'))
    await page.reload()
  }
}

/** Opens a session of the sample data as it is at the start. */
async function open(page: Page, session: string, palette: Palette): Promise<void> {
  await page.evaluate((name) => localStorage.setItem('minke.palette', name), palette)
  await page.goto('about:blank') // Another address after the # alone would not load the page again.
  await page.goto(`/?sample#/sessions/${session}`)
  await page.getByRole('main', { name: 'Conversation' }).waitFor()
}

async function showBranch(page: Page, palette: Palette): Promise<void> {
  await open(page, 'harbor-api/HAR-142', palette)
  await page.getByRole('button', { name: 'Commit', exact: true }).click()
  await page.getByRole('tab', { name: 'Branch' }).waitFor()
}

/** The Branch window, and a terminal in the pane below it. */
async function showBranchAndTerminal(page: Page, palette: Palette): Promise<void> {
  await showBranch(page, palette)
  const sidebar = page.getByRole('complementary', { name: 'Sidebar' })
  await sidebar.getByRole('button', { name: 'Open a window' }).click()
  await page.getByRole('menuitem', { name: /^Terminal/ }).click()
  await sidebar.getByRole('button', { name: /^Move Terminal.* below$/ }).click()
  await sidebar.getByRole('log', { name: 'Terminal output' }).waitFor()
  // Tall enough for all that the terminal holds.
  const divider = sidebar.getByRole('separator', { name: 'Height of the lower pane' })
  const { x, y, width } = (await divider.boundingBox())!
  await page.mouse.move(x + width / 2, y + 1)
  await page.mouse.down()
  await page.mouse.move(x + width / 2, y - 64, { steps: 4 })
  await page.mouse.up()
  // The real app does not name the shell.
  await sidebar.getByText('zsh', { exact: true }).evaluate((name) => name.remove())
}

async function showChanges(page: Page, palette: Palette): Promise<void> {
  await open(page, 'harbor-api/HAR-142', palette)
  await page.getByRole('button', { name: /files changed/ }).click()
  await page.getByRole('region', { name: 'Diff' }).waitFor()
  // The real app shows whole diffs, and has no such note.
  await page
    .getByText('not in the sample data')
    .evaluateAll((notes) => notes.forEach((note) => note.remove()))
}

async function picture(page: Page): Promise<Buffer> {
  // Nothing under the pointer, and nothing focused.
  await page.mouse.move(0, 0)
  await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur())
  return page.screenshot({ animations: 'disabled' })
}

async function save(page: Page, name: string): Promise<void> {
  await writeFile(`${FOLDER}${name}.png`, await picture(page))
}

/** The same session in each palette, on one picture. */
async function savePalettes(page: Page): Promise<void> {
  const figures: string[] = []
  for (const palette of PALETTES) {
    await showChanges(page, palette)
    const data = (await picture(page)).toString('base64')
    figures.push(
      `<figure><img src="data:image/png;base64,${data}"><figcaption>${palette}</figcaption></figure>`
    )
  }
  await page.goto('about:blank')
  await page.setContent(`<!doctype html><style>
    body { display: grid; grid-template-columns: repeat(3, 1fr); gap: 20px; margin: 0; padding: 24px; background: #8a8f94 }
    figure { margin: 0; font: 600 15px system-ui; text-align: center; color: #fff }
    img { width: 100%; border-radius: 8px; display: block; margin-bottom: 8px }
  </style>${figures.join('')}`)
  const { height } = (await page.locator('body').boundingBox())!
  await page.setViewportSize({ width: SIZE.width, height: Math.ceil(height) })
  await save(page, 'palettes')
}
