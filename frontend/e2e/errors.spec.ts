import { expect, expectIdle, startedWith, test } from './projects'

// What the design calls errors: those of a session in its chat, those of all sessions in a popup.

test('an error of one session is in its chat, and leaves a line once solved', async ({
  page,
  shell,
  repository
}) => {
  const { chat, strip, navbar } = await startedWith(page, shell, repository, 'busy')

  const error = chat.getByRole('region', { name: 'Error' })
  await expect(error).toContainText('Claude’s servers are busy')
  await expect(error.getByText('Repeated 529')).toBeHidden()
  await error.getByRole('button', { name: 'Details' }).click()
  await expect(error).toContainText('Repeated 529')
  await expect(strip.getByText('Stopped')).toBeVisible()
  await expect(strip.getByRole('button', { name: 'Continue' })).toBeHidden()
  await expect(navbar.getByRole('button', { name: /^first Needs you/ })).toContainText(
    'Stopped, servers busy'
  )

  await error.getByRole('button', { name: 'Try again' }).click()
  await expect(error).toBeHidden()
  await expect(chat.getByText('Claude’s servers were busy.')).toBeVisible()
  await expectIdle(page, 'first')
})

test('a usage limit is one popup, and moves into the chat when it is closed', async ({
  page,
  shell,
  repository
}) => {
  const { chat, navbar } = await startedWith(page, shell, repository, 'limit')

  const popup = page.getByRole('status', { name: 'Notices' })
  await expect(popup).toContainText('Usage limit reached')
  await expect(popup).toContainText(/It stopped 1 session, and resets at \d/)
  await expect(chat.getByText('Stopped, usage limit reached.')).toBeVisible()
  const error = chat.getByRole('region', { name: 'Error' })
  await expect(error).toBeHidden()
  await expect(navbar.getByRole('button', { name: /^first Needs you/ })).toContainText(
    'Usage limit until'
  )

  await popup.getByRole('button', { name: /^Close/ }).click()
  await expect(popup).not.toContainText('Usage limit')
  await expect(error).toContainText('Usage limit reached')

  // The turn that the limit has cut goes on.
  await error.getByRole('button', { name: 'Try again' }).click()
  await expect(error).toBeHidden()
  await expect(chat.getByText('You asked Claude to go on.')).toBeVisible()
  await expect(navbar.getByRole('button', { name: /^first/ })).toContainText('Idle')
})

test('trying again by itself asks for nothing', async ({ page, shell, repository }) => {
  const { chat, strip, navbar } = await startedWith(page, shell, repository, 'retry')

  const error = chat.getByRole('region', { name: 'Error' })
  await expect(error).toContainText('Claude’s servers are busy')
  await expect(error).toContainText(/Trying again in \d+s, attempt 3 of 10/)
  await expect(error.getByRole('button')).toHaveCount(0)
  await expect(navbar.getByRole('button', { name: /^first Working/ })).toContainText('Trying again')

  await strip.getByRole('button', { name: 'Stop' }).click()
  await expect(error).toBeHidden()
})

test('a crash shows what Claude Code wrote', async ({ page, shell, repository }) => {
  const { chat } = await startedWith(page, shell, repository, 'crash')

  const error = chat.getByRole('region', { name: 'Error' })
  await expect(error).toContainText('Claude Code stopped unexpectedly')
  await error.getByRole('button', { name: 'Details' }).click()
  await expect(error).toContainText('EIO: i/o error')
  await error.getByRole('button', { name: 'Restart' }).click()
  await expect(error).toBeHidden()
})
