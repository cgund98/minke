import type { Page } from '@playwright/test'
import { expect, expectIdle, startedWith, test } from './projects'

// Real shells, in the sandbox that restricts nothing.

const sidebar = (page: Page) => page.getByRole('complementary', { name: 'Sidebar' })
const tab = (page: Page, name: string) => page.getByRole('tab', { name, exact: true })
/** What is on the screen. */
const screen = (page: Page) => sidebar(page).locator('.xterm-rows')
const keyboard = (page: Page, name: string) =>
  sidebar(page).getByRole('textbox', { name: new RegExp(`^${name}\\.`) })

async function openTerminal(page: Page, name: string) {
  const add = sidebar(page).getByRole('button', { name: 'Open a window' })
  await add.click()
  await page.getByRole('menuitem', { name: 'Terminal' }).click()
  await expect(keyboard(page, name)).toBeFocused()
  await expect(screen(page)).toContainText('$')
}

/** Starts a server in the terminal in front, and returns its address. */
async function serve(page: Page, says: string): Promise<string> {
  await page.keyboard.type(
    `node -e 'const s = require("http").createServer((q, r) => r.end("${says}")).listen(0, "127.0.0.1", () => console.log("port=" + s.address().port + "="))'\n`
  )
  await expect(screen(page)).toContainText(/port=\d+=/)
  const port = (await screen(page).textContent())!.match(/port=(\d+)=/)![1]
  return `http://127.0.0.1:${port}`
}
const answers = async (address: string) => {
  try {
    return await (await fetch(address)).text()
  } catch {
    return 'nothing'
  }
}

test('servers run in two tabs, through a reload, and end with their tab', async ({
  page,
  shell,
  repository
}) => {
  await startedWith(page, shell, repository, 'say hello')
  await expectIdle(page, 'first') // Now the sandbox runs.
  await page.getByRole('button', { name: 'Show sidebar' }).click()
  await openTerminal(page, 'Terminal 1')
  await expect(sidebar(page).getByText('On this computer')).toBeVisible()
  const web = await serve(page, 'web')
  await openTerminal(page, 'Terminal 2')
  const api = await serve(page, 'api')
  expect(await answers(web)).toBe('web')

  await tab(page, 'Terminal 1').click()
  await expect(screen(page)).toContainText(web.split(':').at(-1)!)

  await page.reload()
  await expect(tab(page, 'Terminal 2')).toBeVisible()
  await expect(screen(page)).toContainText(web.split(':').at(-1)!)
  await tab(page, 'Terminal 2').click()
  await expect(screen(page)).toContainText(api.split(':').at(-1)!)

  await sidebar(page).getByRole('button', { name: 'Close Terminal 1' }).click()
  await expect.poll(() => answers(web)).toBe('nothing')
  expect(await answers(api)).toBe('api')

  // Ctrl+C reaches the program.
  await tab(page, 'Terminal 2').click()
  await expect(keyboard(page, 'Terminal 2')).toBeFocused()
  await page.keyboard.press('Control+c')
  await expect.poll(() => answers(api)).toBe('nothing')
})

test('after a restart, each new shell is where the last one was', async ({
  page,
  shell,
  repository
}) => {
  await startedWith(page, shell, repository, 'say hello')
  await expectIdle(page, 'first') // Now the sandbox runs.
  await page.getByRole('button', { name: 'This computer' }).click()
  await openTerminal(page, 'Terminal 1')
  await page.keyboard.type('mkdir web; cd web; pwd\n')
  await expect(screen(page)).toContainText('/first/web')
  await openTerminal(page, 'Terminal 2')

  // It looks for the folder a second after Enter, and nothing on the screen tells that it has.
  let round = 0
  await expect(async () => {
    round++
    await tab(page, 'Environment').click()
    await sidebar(page).getByRole('button', { name: 'Restart' }).click()
    await tab(page, 'Terminal 1').click()
    await expect(sidebar(page).getByText('The sandbox was stopped or restarted.')).toBeVisible()
    // What the old shell has written can still be read.
    await expect(screen(page)).toContainText(round === 1 ? '/first/web' : `round=${round - 1}=`)
    await sidebar(page).getByRole('button', { name: 'New shell' }).click()
    await expect(screen(page)).not.toContainText(round === 1 ? '/first/web' : `round=${round - 1}=`)
    await page.keyboard.type(`pwd; cd web 2>/dev/null; echo round=$((${round}))=\n`)
    await expect(screen(page)).toContainText(`round=${round}=`)
    expect(await screen(page).textContent()).toContain('/first/web')
  }).toPass({ intervals: [2000] })
  await page.keyboard.type('exit 3\n')
  await expect(sidebar(page).getByText('The shell has ended with code 3.')).toBeVisible()
  await tab(page, 'Terminal 2').click()
  await sidebar(page).getByRole('button', { name: 'New shell' }).click()
  await page.keyboard.type('pwd\n')
  await expect(screen(page)).toContainText('/first')
  await expect(screen(page)).not.toContainText('/first/web')
})

test('the keys of the shell stay in it, and there is a way out', async ({
  page,
  shell,
  repository
}) => {
  await startedWith(page, shell, repository, 'say hello')
  await expectIdle(page, 'first') // Now the sandbox runs.
  await page.getByRole('button', { name: 'Show sidebar' }).click()
  await openTerminal(page, 'Terminal 1')
  await page.keyboard.press('Control+k')
  await page.keyboard.press('Tab')
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(keyboard(page, 'Terminal 1')).toBeFocused()
  await page.keyboard.press('Meta+k')
  await expect(page.getByRole('dialog')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(keyboard(page, 'Terminal 1')).toBeFocused()
  await page.keyboard.press('Control+Shift+Tab')
  await expect(tab(page, 'Terminal 1')).toBeFocused()

  // A screen reader gets the text once it is asked for. Without that, text needs no key.
  await keyboard(page, 'Terminal 1').focus()
  await page.keyboard.insertText('echo 日本語 é')
  await page.keyboard.press('Enter')
  await expect(screen(page)).toContainText(/echo.*日本語 é.*日本語 é/)
  const lines = sidebar(page).getByRole('list').getByRole('listitem')
  await expect(lines).toHaveCount(0)
  await sidebar(page).getByRole('button', { name: 'Screen reader support' }).press('Enter')
  await expect(lines.filter({ hasText: /^日本語 é/ })).toHaveCount(1)
})
