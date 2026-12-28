import { fireEvent, render, screen } from '@testing-library/svelte'
import { expect, test, vi } from 'vitest'
import { Draft } from '../../state/draft.svelte'
import type { Skill } from '../../state/skills'
import Composer from './Composer.svelte'

const skill = (name: string, description = '', more: Partial<Skill> = {}): Skill => ({
  name,
  description,
  group: 'project',
  hasFile: true,
  available: true,
  problems: [],
  warnings: [],
  ...more
})
const LIST = [
  skill('write-pr', 'Writes a pull request', { argumentHint: '[branch]' }),
  skill('deploy', 'Puts it live', { group: 'yours' }),
  skill('slow', 'Not in the sandbox yet', { available: false })
]

function setup() {
  const draft = new Draft()
  const refresh = vi.fn()
  const onsend = vi.fn()
  render(Composer, { draft, models: [], skills: { list: LIST, refresh }, onsend })
  const box = screen.getByRole('textbox', { name: 'Message Claude' }) as HTMLTextAreaElement
  return { draft, box, refresh, onsend }
}

async function type(box: HTMLTextAreaElement, text: string, inputType = 'insertText') {
  box.value = text
  await fireEvent.input(box, { inputType })
}

test('a slash in an empty box opens the list, with what follows as the search', async () => {
  const { box, draft, refresh } = setup()
  await type(box, '/wri')
  const search = await screen.findByRole('combobox', { name: 'Search skills' })
  expect((search as HTMLInputElement).value).toBe('wri')
  expect(draft.text).toBe('')
  expect(refresh).toHaveBeenCalled()
  expect(screen.getByText('write-pr')).toBeTruthy()
  expect(screen.queryByText('deploy')).toBeNull()
})

test('a chosen skill waits as a chip, and the box says what to add', async () => {
  const { box, draft } = setup()
  await type(box, '/')
  await fireEvent.click(await screen.findByText('write-pr'))
  expect(draft.skill?.name).toBe('write-pr')
  expect(screen.getByRole('list', { name: 'Files to send' }).textContent).toContain('write-pr')
  expect(box.placeholder).toBe('[branch]')
})

test('a skill that the sandbox lacks cannot be chosen', async () => {
  const { box, draft } = setup()
  await type(box, '/')
  expect(await screen.findByText('Rebuild the sandbox to use it')).toBeTruthy()
  await fireEvent.click(screen.getByText('slow'))
  expect(draft.skill).toBeUndefined()
})

test('backspace in an empty box takes the skill away', async () => {
  const { box, draft } = setup()
  draft.skill = LIST[0]
  await fireEvent.keyDown(box, { key: 'Backspace' })
  expect(draft.skill).toBeUndefined()
})

test('a pasted command with a known name becomes a skill and words', async () => {
  const { box, draft } = setup()
  await type(box, '/write-pr for the fix', 'insertFromPaste')
  expect(draft.skill?.name).toBe('write-pr')
  expect(draft.text).toBe('for the fix')
})

test('a name that is not known stays text, and so does a path', async () => {
  const { box, draft } = setup()
  await type(box, '/nothing at all', 'insertFromPaste')
  expect(draft.text).toBe('/nothing at all')
  expect(draft.skill).toBeUndefined()
  await type(box, '/etc/hosts is odd', 'insertFromPaste')
  expect(draft.text).toBe('/etc/hosts is odd')
})

test('a skill can be sent alone', async () => {
  const { draft, onsend } = setup()
  draft.skill = LIST[0]
  await fireEvent.click(screen.getByRole('button', { name: 'Send message' }))
  expect(onsend).toHaveBeenCalled()
})

test('with nothing in it, nothing is sent', () => {
  setup()
  expect((screen.getByRole('button', { name: 'Send message' }) as HTMLButtonElement).disabled).toBe(
    true
  )
})

test('what is typed before the search has the focus goes to the search', async () => {
  const { box, draft } = setup()
  await type(box, '/')
  await screen.findByRole('combobox', { name: 'Search skills' })
  await type(box, 'wr')
  expect((screen.getByRole('combobox', { name: 'Search skills' }) as HTMLInputElement).value).toBe(
    'wr'
  )
  expect(draft.text).toBe('')
})
