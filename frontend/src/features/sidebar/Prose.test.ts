import { render, screen } from '@testing-library/svelte'
import { expect, test, vi } from 'vitest'
import Prose from './Prose.svelte'

const words = (container: Element) => container.textContent!.replace(/\s+/g, ' ').trim()

test('adds no space around marks', () => {
  const { container } = render(Prose, { text: 'a(**b**), `c`. *d*! [`e`](e.md), [f](f.md).' })
  expect(words(container)).toBe('a(b), c. d! e, f.')
})

test('opens links and paths in a chat', () => {
  const onfile = vi.fn()
  render(Prose, {
    text: 'See [the **guide**](docs/a.md), `src/a.ts:12`, and `node.js`.\n\n- [web](https://x.com)',
    chatIn: '/work',
    onfile
  })
  const links = screen.getAllByRole('link')
  expect(links.map((link) => link.textContent)).toEqual(['the guide', 'src/a.ts:12'])
  for (const link of links) link.click()
  expect(onfile.mock.calls).toEqual([
    [{ path: 'docs/a.md', line: undefined }],
    [{ path: 'src/a.ts', line: 12 }]
  ])
})

test('code in a link is part of that link', () => {
  render(Prose, {
    text: '[**`src/a.ts`**](b.md) [`src/a.ts`](https://x.com)',
    chatIn: '/work',
    onfile: vi.fn()
  })
  expect(screen.getByRole('link').title).toBe('b.md')
})

test('a picture in a link is part of that link', () => {
  const onfile = vi.fn()
  render(Prose, { text: '[![Shot](shot.png)](guide.md)', path: 'a.md', onfile })
  screen.getByRole('link', { name: 'Shot' }).click()
  expect(onfile.mock.calls).toEqual([[{ path: 'guide.md', line: undefined }]])
})

test('shows the deepest text that is read as Markdown', () => {
  const text = Array.from({ length: 29 }, (_, index) => `${'  '.repeat(index)}- a`).join('\n')
  render(Prose, { text })
  expect(screen.getAllByRole('listitem')).toHaveLength(29)
})

test('in a file, only links are links', () => {
  render(Prose, { text: '[a](b.md) `src/a.ts`', path: 'docs/a.md', onfile: vi.fn() })
  expect(screen.getByRole('link').title).toBe('docs/b.md')
})

/** Everything is in sight. */
function stubObserver() {
  vi.stubGlobal(
    'IntersectionObserver',
    class {
      constructor(private readonly seen: (entries: { isIntersecting: boolean }[]) => void) {}
      observe() {
        queueMicrotask(() => this.seen([{ isIntersecting: true }]))
      }
      disconnect() {}
    }
  )
}

test('a mermaid block is a diagram, and other blocks stay code', async () => {
  stubObserver()
  const diagram = await import('./diagram')
  const draw = vi.spyOn(diagram, 'draw').mockResolvedValue({
    svg: new Blob(['<svg/>'], { type: 'image/svg+xml' }),
    width: 10,
    height: 5
  })
  render(Prose, { text: '```mermaid\ngraph TD\n  A-->B\n```\n\n```js\nconst a = 1\n```' })
  expect(await screen.findByRole('img', { name: 'Diagram' })).toBeTruthy()
  expect(draw).toHaveBeenCalledTimes(1)
  expect(draw.mock.calls[0]![0]).toBe('graph TD\n  A-->B')
  expect(screen.getAllByRole('region', { name: 'Code' })).toHaveLength(1)
  draw.mockRestore()
  vi.unstubAllGlobals()
})

test('a diagram that cannot be read is code, with the error only when Claude has stopped', async () => {
  stubObserver()
  const diagram = await import('./diagram')
  vi.spyOn(diagram, 'draw').mockResolvedValue({ error: 'Parse error on line 1' })
  const text = '```mermaid\ngraph TD\n  A--\n```'
  const working = render(Prose, { text, waits: true })
  expect(await screen.findByRole('region', { name: 'Diagram source' })).toBeTruthy()
  expect(screen.queryByText('Parse error on line 1')).toBeNull()
  working.unmount()
  render(Prose, { text })
  expect(await screen.findByText('Parse error on line 1')).toBeTruthy()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})
