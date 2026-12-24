import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { terminalScreen } from './terminal-screen'

let element: HTMLElement
beforeEach(() => {
  element = document.createElement('div')
  document.body.append(element)
})
afterEach(() => element.remove())

test('what still waits to be drawn is gone after clear', async () => {
  const screen = terminalScreen(element, {
    label: 'Terminal 1',
    ontype: () => {},
    onresize: () => {},
    onleave: () => {}
  })
  const draw = (text: string) =>
    new Promise<void>((done) => screen.draw(new TextEncoder().encode(text), done))
  const shown = () => element.querySelector('.xterm-accessibility')?.textContent
  void draw('earlier ')
  screen.clear()
  await draw('later')
  screen.setReadable(true)
  await vi.waitFor(() => expect(shown()).toContain('later'))
  expect(shown()).not.toContain('earlier')
  screen.dispose()
})
