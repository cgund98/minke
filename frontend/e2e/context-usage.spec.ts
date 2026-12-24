import { expect, expectIdle, startedWith, test } from './projects'

test('the ring shows how full the context is, and what fills it', async ({
  page,
  shell,
  repository
}) => {
  const ring = page.getByRole('button', { name: /^Context usage:/ })
  await page.goto('/')
  await expect(page.getByRole('textbox', { name: 'Message Claude' })).toBeVisible()
  await expect(ring).toBeHidden()

  await startedWith(page, shell, repository, 'hang')
  await expect(ring).toHaveAccessibleName('Context usage: 40%') // While Claude works.

  await page.getByRole('textbox', { name: 'Message Claude' }).fill('say Hello')
  await page.keyboard.press('Enter')
  await expectIdle(page, 'first')
  await expect(ring).toHaveAccessibleName('Context usage: 70%')

  await ring.click()
  const panel = page.getByRole('dialog', { name: 'Context usage' })
  await expect(panel).toContainText('140k of 200k tokens')
  await expect(panel.getByRole('listitem')).toHaveText([
    /Messages\s*120k/,
    /Tools\s*17k/,
    /System prompt\s*3k/,
    /Memory files\s*400/,
    /Free\s*60k/
  ])
  await page.keyboard.press('Escape')
  await expect(panel).toBeHidden()
  await expect(ring).toBeFocused()

  await page.reload()
  await expect(ring).toHaveAccessibleName('Context usage: 70%')
})
