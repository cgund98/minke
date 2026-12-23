import { expect, expectIdle, startedWith, test } from './projects'

// What happens in a chat while Claude works.

test('text shows while Claude writes it, and stays after Stop', async ({
  page,
  shell,
  repository
}) => {
  const { chat, strip } = await startedWith(page, shell, repository, 'write Half a thought')
  const text = chat.getByText('Half a thought', { exact: true })
  await expect(text).toBeVisible()
  await expect(strip).toContainText('Working')

  await strip.getByRole('button', { name: 'Stop' }).click()
  await expect(strip).toContainText('Stopped')
  await expect(text).toBeVisible()
  await page.reload()
  await expect(text).toBeVisible()
})

test('Claude asks a question, and goes on with the answer', async ({ page, shell, repository }) => {
  const { chat, strip, navbar } = await startedWith(page, shell, repository, 'question')
  await expect(strip.getByRole('heading', { name: 'Claude has a question' })).toBeVisible()
  await expect(navbar.getByRole('button', { name: /^first Needs you/ })).toBeVisible()
  const answer = strip.getByRole('button', { name: 'Answer' })
  await expect(answer).toBeDisabled()

  await strip.getByRole('radio', { name: 'Coffee' }).check()
  await answer.click()
  await expect(chat).toContainText('You chose Coffee')
  await expectIdle(page, 'first')
})

test('a new message takes back what Claude asked', async ({ page, shell, repository }) => {
  const { chat, strip, navbar } = await startedWith(page, shell, repository, 'ask')
  const approval = strip.getByRole('group', { name: 'Claude asks' })
  await expect(approval).toBeVisible()
  await expect(navbar.getByRole('button', { name: /^first Needs you/ })).toBeVisible()

  await page.getByRole('textbox', { name: 'Message Claude' }).fill('say Never mind')
  await page.keyboard.press('Enter')
  await expect(approval).toBeHidden()
  await expect(chat.getByText('Never mind', { exact: true })).toBeVisible()
  await expectIdle(page, 'first')
})
