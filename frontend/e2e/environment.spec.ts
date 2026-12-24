import { expect, startedWith, test } from './projects'

// The sandbox of a real session. Without Docker, that is the one that restricts nothing.

test('the environment says where Claude works, and stops and starts it', async ({
  page,
  shell,
  repository
}) => {
  await startedWith(page, shell, repository, 'say hello')
  await page.getByRole('button', { name: 'This computer' }).click()

  const status = page.getByRole('status').filter({ hasText: /this computer|Sandbox/ })
  await expect(status).toContainText('Running on this computer')
  await page.getByRole('button', { name: /What it can reach/ }).click()
  await expect(page.getByText('because this session has no container')).toBeVisible()
  await expect(page.getByText('New sessions get one, unless')).toBeVisible()

  await page.getByRole('button', { name: 'Open in' }).click()
  await page.getByRole('menuitem', { name: 'Zed' }).click()
  const folder = `${repository}/.minke/worktrees/first`
  await expect.poll(() => shell.opened).toEqual([{ app: 'zed', folder }])

  await page.getByRole('button', { name: 'Stop', exact: true }).click()
  await expect(status).toContainText('Sandbox stopped')
  const row = page
    .getByRole('navigation', { name: 'Sessions' })
    .getByRole('button', { name: /^first/ })
  await expect(row).toContainText('Stopped')
  await page.getByRole('button', { name: 'Start', exact: true }).click()
  await expect(status).toContainText('Running on this computer')
  await expect(row).not.toContainText('Stopped')
})
