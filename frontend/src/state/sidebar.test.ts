import { beforeEach, expect, test } from 'vitest'
import { Sidebar, SidebarSize } from './sidebar.svelte'

let sidebar: Sidebar
beforeEach(() => {
  sidebar = new Sidebar()
  for (const id of ['changes', 'files', 'terminal'] as const) sidebar.show(id)
})

test('a window that is open is shown where it is', () => {
  sidebar.move('terminal', sidebar.bottom)
  sidebar.show('terminal', sidebar.top)

  expect(sidebar.top.tabs).toEqual(['changes', 'files'])
  expect(sidebar.bottom.tabs).toEqual(['terminal'])
})

test('closing the front tab shows its neighbor', () => {
  sidebar.show('files')
  sidebar.close('files')
  expect(sidebar.top.active).toBe('terminal')
  sidebar.close('terminal')
  expect(sidebar.top.active).toBe('changes')
})

test('when the upper pane is empty, the lower one takes its place', () => {
  sidebar.move('terminal', sidebar.bottom)
  sidebar.close('changes')
  sidebar.close('files')

  expect(sidebar.top.tabs).toEqual(['terminal'])
  expect(sidebar.bottom.tabs).toEqual([])
})

test('tabs move before another tab, to the end, and by one place', () => {
  sidebar.move('terminal', sidebar.top, 'changes')
  expect(sidebar.top.tabs).toEqual(['terminal', 'changes', 'files'])
  sidebar.move('terminal', sidebar.top)
  expect(sidebar.top.tabs).toEqual(['changes', 'files', 'terminal'])
  sidebar.top.shift('files', -1)
  sidebar.top.shift('files', -1)
  expect(sidebar.top.tabs).toEqual(['files', 'changes', 'terminal'])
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
