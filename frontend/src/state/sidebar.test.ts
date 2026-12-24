import { beforeEach, expect, test } from 'vitest'
import {
  attachmentOf,
  attachmentWindow,
  isTerminal,
  Sidebar,
  SidebarSize,
  terminalOf,
  type WindowId
} from './sidebar.svelte'

let sidebar: Sidebar
beforeEach(() => {
  sidebar = new Sidebar()
  for (const id of ['changes', 'files', 'environment'] as const) sidebar.show(id)
})

test('a window that is open is shown where it is', () => {
  sidebar.move('environment', sidebar.bottom)
  sidebar.show('environment', sidebar.top)

  expect(sidebar.top.tabs).toEqual(['changes', 'files'])
  expect(sidebar.bottom.tabs).toEqual(['environment'])
})

test('closing the front tab shows its neighbor', () => {
  sidebar.show('files')
  sidebar.close('files')
  expect(sidebar.top.active).toBe('environment')
  sidebar.close('environment')
  expect(sidebar.top.active).toBe('changes')
})

test('when the upper pane is empty, the lower one takes its place', () => {
  sidebar.move('environment', sidebar.bottom)
  sidebar.close('changes')
  sidebar.close('files')

  expect(sidebar.top.tabs).toEqual(['environment'])
  expect(sidebar.bottom.tabs).toEqual([])
})

test('tabs move before another tab, to the end, and by one place', () => {
  sidebar.move('environment', sidebar.top, 'changes')
  expect(sidebar.top.tabs).toEqual(['environment', 'changes', 'files'])
  sidebar.move('environment', sidebar.top)
  expect(sidebar.top.tabs).toEqual(['changes', 'files', 'environment'])
  sidebar.top.shift('files', -1)
  sidebar.top.shift('files', -1)
  expect(sidebar.top.tabs).toEqual(['files', 'changes', 'environment'])
})

test('showing a change unfolds its file', () => {
  sidebar.toggle('diff:a.ts')
  sidebar.showChange('a.ts')
  expect(sidebar.toggled.has('diff:a.ts')).toBe(false)
  expect(sidebar).toMatchObject({ scope: 'all', target: 'a.ts' })
})

test('the chat keeps its smallest width, and the sidebar takes over when there is no room', () => {
  const size = new SidebarSize()
  size.outer = { width: 1100, height: 720 }
  expect(size.width).toBe(432)
  size.width = 100
  expect(size.width).toBe(360)

  expect(size.fills).toBe(false)
  size.outer.width = 900
  expect(size.fills).toBe(true)
})

test('a file opens at a line, and without one stays where it is', () => {
  sidebar.showFile({ path: 'a.ts', line: 3 })
  expect(sidebar.top.active).toBe('file:a.ts')
  expect(sidebar.place).toEqual({ path: 'a.ts', line: 3 })
  sidebar.showFile({ path: 'a.ts' })
  expect(sidebar.place).toBeUndefined()
})

test('a window that takes the place of another moves there from elsewhere', () => {
  const sidebar = new Sidebar()
  sidebar.show('files')
  sidebar.show('file:a.png')
  sidebar.show('changes')
  sidebar.show('file:a.png')
  sidebar.replace('file:a.png', 'file:b.png')
  expect(sidebar.top.tabs).toEqual(['files', 'file:b.png', 'changes'])
  expect(sidebar.top.active).toBe('file:b.png')

  sidebar.move('changes', sidebar.bottom)
  sidebar.replace('file:b.png', 'changes')
  expect(sidebar.top.tabs).toEqual(['files', 'changes'])
  expect(sidebar.bottom.tabs).toEqual([])
})

test('the window of an attachment knows its ID and its name', () => {
  const file = { id: '1-2', name: 'a: b.png' }
  expect(attachmentOf(attachmentWindow(file))).toEqual(file)
})

test('a terminal is a new one each time, with the lowest number that is free', () => {
  const closed: string[] = []
  const sidebar = new Sidebar((id) => closed.push(id))
  const numberOf = (id: WindowId) => isTerminal(id) && terminalOf(id).number
  const first = sidebar.showTool('terminal')
  const second = sidebar.showTool('terminal')
  expect([first, second].map(numberOf)).toEqual([1, 2])
  expect(sidebar.top.tabs).toEqual([first, second])

  // Moving takes a tab out of its pane too, and must not end the shell.
  sidebar.move(second, sidebar.bottom)
  sidebar.move(first, sidebar.bottom)
  expect(closed).toEqual([])
  sidebar.close(first)
  expect(closed).toEqual([first])
  expect(numberOf(sidebar.showTool('terminal'))).toBe(1)
})
