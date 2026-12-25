import type { Page } from '@playwright/test'
import { expect, expectIdle, startedWith, test } from './projects'
import { test as sample } from './test'

const sidebar = (page: Page) => page.getByRole('complementary', { name: 'Sidebar' })
const detail = (page: Page) => page.getByRole('region', { name: 'The call in full' })

test('shows each call in full, and steps through them', async ({ page, shell, repository }) => {
  const { chat } = await startedWith(page, shell, repository, 'work')
  await expectIdle(page, 'first')
  await expect(chat.getByText('Worked')).toBeVisible()
  const summary = chat.getByRole('button', { name: /^Edited 2 files/ })
  await expect(summary).toHaveText(
    /^Edited 2 files, read 1 file, asked a subagent, ran 2 commands\s*1 failed, then passed/
  )
  await summary.click()

  // The chat has only the start of a long output. The end is in the CLI's record.
  await chat.getByRole('button', { name: /^Ran make test Failed, exit 2/ }).click()
  await expect(detail(page)).toBeFocused()
  await expect(detail(page).getByText('the needle is missing')).toBeInViewport()
  await expect(sidebar(page).getByText(/^Shell · exit 2 · /)).toBeVisible()
  // Beside the sidebar the summary wraps, but not the time in it.
  expect((await summary.locator('.time').boundingBox())!.height).toBeLessThan(25)

  await page.keyboard.press('ArrowRight')
  await expect(sidebar(page).getByText('4 of 7')).toBeVisible()
  await expect(detail(page).getByText('export const a = 3')).toBeVisible()
  await expect(chat.getByRole('button', { name: /^Edited a\.ts/ })).toHaveAttribute(
    'aria-current',
    'true'
  )
  await sidebar(page).getByRole('button', { name: 'Previous call' }).click()
  await sidebar(page).getByRole('button', { name: 'Previous call' }).click()
  await expect(detail(page).getByText('export const b = 2')).toBeVisible()

  // A subagent has its own calls, which are in its detail while no list shows them.
  await chat.getByRole('button', { name: /^Subagent Look around 1 call/ }).click()
  await expect(detail(page)).toContainText('Find everything.')
  await expect(detail(page)).toContainText('There is nothing else.')
  await detail(page)
    .getByRole('button', { name: /^Read c\.ts/ })
    .click()
  await expect(detail(page)).toContainText('export const hidden = 4')
  await expect(sidebar(page).getByText('7 of 7')).toBeVisible()
  await expect(sidebar(page).getByRole('button', { name: 'Next call' })).toBeDisabled()
})

test('the last call keeps its line until something follows it', async ({
  page,
  shell,
  repository
}) => {
  const { chat, strip } = await startedWith(page, shell, repository, 'look')
  const summary = chat.getByRole('button', { name: 'Read 1 file' })
  await expect(summary).toHaveAttribute('aria-expanded', 'false')
  const line = chat.getByRole('button', { name: /^Read a\.ts/ })
  await expect(line).toBeVisible()
  await strip.getByRole('button', { name: 'Stop' }).click()
  await expect(chat).toContainText('Claude was interrupted.')
  await expect(line).toBeHidden()
  await expect(summary).toBeVisible()
})

test('shows what a subagent in the background said, not that it was started', async ({
  page,
  shell,
  repository
}) => {
  const { chat } = await startedWith(page, shell, repository, 'background')
  await expectIdle(page, 'first')
  await chat.getByRole('button', { name: /^Asked a subagent/ }).click()
  await chat.getByRole('button', { name: /Look later/ }).click()
  await expect(detail(page)).toContainText('Found one file.')
  await expect(detail(page).getByRole('button', { name: /^Read c\.ts/ })).toBeVisible()
  await expect(detail(page)).not.toContainText('It was started.')
  await expect(sidebar(page).getByText('Agent · in the background', { exact: false })).toBeVisible()
})

test('finds words in whole outputs, and leads back to the chat', async ({
  page,
  shell,
  repository
}) => {
  const { chat } = await startedWith(page, shell, repository, 'work')
  await expectIdle(page, 'first')
  await page.getByRole('button', { name: 'Show sidebar' }).click()
  await sidebar(page)
    .getByRole('button', { name: /^Activity/ })
    .click()
  await expect(sidebar(page).getByText('1 of 7')).toBeVisible()

  const find = sidebar(page).getByRole('textbox', { name: 'Find in calls and output' })
  await find.fill('NEEDLE')
  await expect(sidebar(page).getByText('1 of 1')).toBeVisible()
  await expect(detail(page).getByText('the needle is missing')).toBeInViewport()
  await find.fill('hidden')
  await expect(detail(page)).toContainText('export const hidden = 4')
  await find.fill('nowhere')
  await expect(sidebar(page).getByText('Nothing matches.')).toBeVisible()
  await find.fill('make')
  await expect(sidebar(page).getByText('1 of 2')).toBeVisible()
  await find.press('Enter')
  await expect(sidebar(page).getByText('2 of 2')).toBeVisible()
  await find.fill('')

  await sidebar(page).getByTitle('List every call').click()
  const list = sidebar(page).getByRole('region', { name: 'Calls', exact: true })
  await expect(list.getByRole('listitem')).toHaveCount(7)
  await sidebar(page).getByRole('combobox', { name: 'Show: All calls' }).click()
  await page.getByRole('option', { name: /^Failed/ }).click()
  await expect(list.getByRole('listitem')).toHaveCount(1)

  // From a sidebar that covers the chat too.
  await sidebar(page).getByRole('button', { name: 'Fill the window' }).click()
  await expect(chat).toBeHidden()
  await list.getByRole('button', { name: /^Edited 2 files/ }).click()
  await expect(chat.getByRole('button', { name: /^Ran make test Failed/ })).toBeFocused()
})

sample('what was pressed stays in place, and what runs shows', async ({ page }) => {
  await page.goto('/?sample#/sessions/harbor-api/HAR-142')
  const chat = page.getByRole('main', { name: 'Conversation' })
  const summary = chat.getByRole('button', { name: /^Edited 4 files/ })
  await summary.click()
  const line = chat.getByRole('button', { name: /^Created 0042_delivery_attempts\.sql/ })
  await line.scrollIntoViewIfNeeded()
  const before = (await line.boundingBox())!
  await line.click()
  await expect(detail(page)).toContainText('create table delivery_attempts (')
  await expect.poll(async () => Math.abs((await line.boundingBox())!.y - before.y)).toBeLessThan(2)
  // Long commands are cut. They do not widen the chat.
  expect(await chat.evaluate((main) => main.scrollWidth - main.clientWidth)).toBe(0)

  await page.goto('/?sample#/sessions/harbor-api/HAR-151')
  await expect(chat.getByRole('button', { name: /^Running pnpm test/ })).toBeVisible()
  await expect(chat.getByRole('button', { name: /^Edited 19 files/ })).toHaveAttribute(
    'aria-expanded',
    'false'
  )
})

sample('the chat still follows new text after a call was pressed', async ({ page }) => {
  await page.goto('/?sample#/sessions/harbor-api/HAR-151')
  const chat = page.getByRole('main', { name: 'Conversation' })
  const line = chat.getByRole('button', { name: /^Running pnpm test/ })
  await line.click()
  await expect(detail(page)).toBeVisible()
  // The sidebar is open now, so this moves nothing.
  await line.click()
  await expect(detail(page)).toBeFocused()

  const toEnd = () =>
    chat.evaluate((main) => main.scrollHeight - main.clientHeight - main.scrollTop)
  await expect.poll(toEnd).toBeLessThan(40)
  await line.evaluate(async (element) => {
    // The press is handled over the next frames.
    for (let i = 0; i < 4; i++) await new Promise(requestAnimationFrame)
    const text = document.createElement('div')
    text.style.height = '2000px' // More than fits.
    element.closest('ul')!.append(text)
  })
  expect(await chat.evaluate((main) => main.scrollHeight - main.clientHeight)).toBeGreaterThan(500)
  await expect.poll(toEnd).toBeLessThan(40)
})
