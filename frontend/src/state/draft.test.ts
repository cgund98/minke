import { expect, test } from 'vitest'
import { Draft, type DraftFile } from './draft.svelte'

const file = (name: string, size = 1) => {
  const made = new File(['x'], name, { type: 'image/png' })
  Object.defineProperty(made, 'size', { value: size })
  return made
}
const states = (draft: Draft) => draft.files.map(({ name, state }) => `${name} ${state}`)

test('files are copied one after another, and a failed one can be tried again', async () => {
  const answers = ['', 'The disk is full.', '']
  let atOnce = 0
  const forgotten: DraftFile[] = []
  const draft = new Draft(undefined, {
    copy: async () => {
      expect(++atOnce).toBe(1)
      await Promise.resolve()
      atOnce--
      return answers.shift()!
    },
    forget: (gone) => void forgotten.push(gone)
  })
  draft.attach([file('a'), file('b')])
  expect(draft.blocked).toBe(true)
  await draft.settled()
  expect(states(draft)).toEqual(['a copied', 'b failed'])
  expect(draft.files[1]!.problem).toBe('The disk is full.')
  expect(draft.blocked).toBe(true)

  draft.copy(draft.files[1]!)
  await draft.settled()
  expect(draft.blocked).toBe(false)

  const [first] = draft.files
  draft.remove(first!)
  expect(states(draft)).toEqual(['b copied'])
  expect(forgotten).toEqual([first])
})

test('a file that was taken out before its turn is not copied', async () => {
  const copied: string[] = []
  const copy = ({ name }: DraftFile) => Promise.resolve((copied.push(name), ''))
  const draft = new Draft(undefined, { copy, forget: () => {} })
  draft.attach([file('a'), file('b')])
  draft.remove(draft.files[0]!)
  await draft.settled()
  expect(copied).toEqual(['b'])
})

test('waits also for what is added while it waits', async () => {
  const draft = new Draft(undefined, { copy: () => Promise.resolve(''), forget: () => {} })
  draft.attach([file('a')])
  const settled = draft.settled()
  draft.attach([file('b')])
  await settled
  expect(states(draft)).toEqual(['a copied', 'b copied'])
})

test('without a session, files wait, and then go to the draft of the session', async () => {
  const starting = new Draft()
  starting.attach([file('a')])
  expect(states(starting)).toEqual(['a waiting'])
  expect(starting.blocked).toBe(false)

  const draft = new Draft(undefined, { copy: () => Promise.resolve(''), forget: () => {} })
  draft.adopt(starting.files)
  await draft.settled()
  expect(states(draft)).toEqual(['a copied'])
})

test('says what cannot be sent', () => {
  const draft = new Draft()
  draft.attach([file('huge', 100 * 1024 * 1024 + 1)], ['src'])
  draft.attach(Array.from({ length: 99 }, (_, n) => file(`f${n}`)))
  const refused = draft.files.filter(({ state }) => state === 'refused')
  expect(refused.map(({ problem }) => problem)).toEqual([
    'larger than 100 MB',
    'folders cannot be attached',
    'more than 100 files'
  ])
  expect(draft.blocked).toBe(true)
})

test('pasted pictures get names that tell them apart', () => {
  const draft = new Draft()
  draft.paste([file('image.png')])
  draft.paste([file('image.png'), file('plan.pdf')])
  expect(draft.files.map(({ name }) => name)).toEqual([
    'Pasted image.png',
    'Pasted image 2.png',
    'plan.pdf'
  ])
})
