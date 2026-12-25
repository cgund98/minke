import { fireEvent, render, screen } from '@testing-library/svelte'
import { expect, test, vi } from 'vitest'
import Source from './Source.svelte'

vi.mock('./colorer', () => ({
  colorer: {
    known: (lines: string[]) => lines.map((text) => [{ text, look: 'word' }]),
    ask: () => new Promise(() => {}),
    forget: () => {}
  }
}))

test('shows the lines that each edit replaced', async () => {
  const { container } = render(Source, {
    lines: ['one', 'two', 'three'],
    first: 1,
    path: 'a.go',
    edits: [
      { from: 1, count: 1, was: ['old 1', 'old 2'] },
      { from: 3, count: 1, was: ['old 3'] }
    ],
    wrap: true
  })
  for (const button of screen.getAllByRole('button')) await fireEvent.click(button)
  const code = [...container.querySelectorAll('code')]
  expect(code.map((each) => each.textContent)).toEqual([
    'old 1',
    'old 2',
    'one',
    'two',
    'old 3',
    'three'
  ])
  expect(container.querySelectorAll('code .word')).toHaveLength(6)
})
