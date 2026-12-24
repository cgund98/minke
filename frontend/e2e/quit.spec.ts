import { expect, expectIdle, startedWith, test } from './projects'

test('quitting asks while Claude works or a command runs', async ({ page, shell, repository }) => {
  const question = page.getByRole('alertdialog', { name: 'Quit Minke?' })
  await startedWith(page, shell, repository, 'say hello')
  await expectIdle(page, 'first')

  // A command in a terminal. At its prompt, a shell is nothing to lose.
  const sidebar = page.getByRole('complementary', { name: 'Sidebar' })
  await page.getByRole('button', { name: 'Show sidebar' }).click()
  await sidebar.getByRole('button', { name: 'Open a window' }).click()
  await page.getByRole('menuitem', { name: 'Terminal' }).click()
  await expect(sidebar.locator('.xterm-rows')).toContainText('$')
  await page.keyboard.type('echo $((40+2)); sleep 100\n')
  await expect(sidebar.locator('.xterm-rows')).toContainText('42')
  await shell.requestQuit()
  await expect(question).toContainText('1 command is running in a terminal of first.')
  await page.keyboard.press('Escape')
  await expect(question).toBeHidden()

  // Claude at work, too. Having stayed once, the person is asked again.
  await page.getByRole('textbox', { name: 'Message Claude' }).fill('hang')
  await page.keyboard.press('Enter')
  await expect(page.getByRole('button', { name: 'Stop' })).toBeVisible()
  await shell.requestQuit()
  await expect(question).toContainText('Claude is working in first.')
  await expect(question).toContainText('Claude stops where it is, and the command ends.')
  await question.getByRole('button', { name: 'Cancel' }).click()
  await expect(question).toBeHidden()
  expect(shell.hasQuit).toBe(false)

  await shell.requestQuit()
  await question.getByRole('button', { name: 'Quit' }).click()
  await expect.poll(() => shell.hasQuit).toBe(true)
})

test('quitting with nothing to lose does not ask', async ({ page, shell, repository }) => {
  await startedWith(page, shell, repository, 'say hello')
  await expectIdle(page, 'first')
  await shell.requestQuit()
  await expect.poll(() => shell.hasQuit).toBe(true)
})

test.describe('after a crash', () => {
  // The browser logs that the event stream broke off.
  test.use({ expectedErrors: /Failed to load resource/ })

  test('quitting does not ask', async ({ page, shell }) => {
    await page.goto('/')
    await expect(page.getByRole('navigation', { name: 'Sessions' })).toBeVisible()
    await shell.crashApi()
    await expect(page.getByRole('alert')).toContainText('The local API stopped.')
    await shell.requestQuit()
    await expect.poll(() => shell.hasQuit).toBe(true)
  })
})
