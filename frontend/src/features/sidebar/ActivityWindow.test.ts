import { fireEvent, render, screen } from '@testing-library/svelte'
import { beforeEach, expect, test, vi } from 'vitest'
import { Activity, type CallSource } from '../../state/activity.svelte'
import type { Call } from '../../state/calls'
import { Sidebar, SidebarSize } from '../../state/sidebar.svelte'
import ActivityWindow from './ActivityWindow.svelte'

const call = (key: string): Call => ({
  key,
  kind: 'command',
  name: 'Bash',
  title: key,
  description: '',
  state: 'done',
  result: { output: '' }
})
const find = vi.fn<CallSource['find']>()
let field: HTMLElement

beforeEach(() => {
  find.mockReset()
  const source: CallSource = {
    groups: [{ key: 'a', calls: [call('a'), call('b')] }],
    hasOlder: false,
    working: false,
    loadOlder: async () => false,
    detail: async () => ({ input: '{}', result: { output: '' } }),
    inner: async () => undefined,
    find
  }
  const activity = new Activity(source, new Sidebar())
  render(ActivityWindow, { activity, size: new SidebarSize(), onfile: () => {} })
  field = screen.getByRole('textbox', { name: 'Find in calls and output' })
})

test('Enter goes to the next call, but not while a word is composed', async () => {
  await fireEvent.keyDown(field, { key: 'Enter', isComposing: true })
  await fireEvent.keyDown(field, { key: 'ArrowDown', isComposing: true })
  expect(screen.getByText('1 of 2')).toBeTruthy()
  await fireEvent.keyDown(field, { key: 'Enter' })
  expect(await screen.findByText('2 of 2')).toBeTruthy()
})

test('offers another try when the search did not work', async () => {
  find.mockResolvedValueOnce(undefined).mockResolvedValue([])
  await fireEvent.input(field, { target: { value: 'needle' } })
  const again = await screen.findByRole('button', { name: 'Try again' })
  await fireEvent.click(again)
  await vi.waitFor(() => expect(screen.queryByRole('button', { name: 'Try again' })).toBeNull())
  expect(find).toHaveBeenCalledTimes(2)
})
