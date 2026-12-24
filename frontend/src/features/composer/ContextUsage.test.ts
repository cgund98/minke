import { render, screen } from '@testing-library/svelte'
import { expect, test } from 'vitest'
import ContextUsage from './ContextUsage.svelte'

const usage = (limit: number, messages: number, memory = 0) => ({
  limit,
  parts: [
    { name: 'Messages', tokens: messages },
    { name: 'Memory files', tokens: memory }
  ]
})

test('the ring fills with the context, and opens what it is made of', async () => {
  const { rerender } = render(ContextUsage, { usage: usage(1_000_000, 117_600, 86) })
  screen.getByRole('button', { name: 'Context usage: 12%' }).click()
  const panel = await screen.findByRole('dialog', { name: 'Context usage' })
  expect(panel.textContent).toContain('118k of 1M tokens')
  const rows = () => screen.getAllByRole('listitem').map((row) => row.textContent)
  expect(rows()).toEqual(['Messages118k', 'Memory files86', 'Free882k'])

  await rerender({ usage: usage(200_000, 150_000) })
  expect(screen.getByRole('button', { name: 'Context usage: 75%', hidden: true })).toBeTruthy()
  expect(rows()).toEqual(['Messages150k', 'Memory files0', 'Free50k'])
})

test('a context that is too full for its model shows as full', () => {
  render(ContextUsage, { usage: usage(200_000, 288_000) })
  expect(screen.getByRole('button', { name: 'Context usage: 100%' })).toBeTruthy()
})
