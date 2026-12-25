import { expect, test } from 'vitest'
import type { Schemas } from '../api/events'
import { deletionStatus, deletionWords, type DeletionStep } from './deletion'

type Deletion = Schemas['Deletion']

const info = { name: 'first', isolated: true, runtime: 'docker' }
const needs = (problem: Partial<Schemas['DeletionProblem']>, canCancel = false): Deletion => ({
  state: 'needs_you',
  canCancel,
  problem: { kind: 'files', message: 'It said no.', ...problem }
})

test('the navbar says how far a deletion is', () => {
  const status = (deletion?: Deletion, runtime = 'docker') =>
    deletionStatus({ ...info, runtime, deletion })
  expect(status()).toBeUndefined()
  expect(status({ state: 'working', canCancel: false })).toMatchObject({
    mark: 'working',
    text: 'Deleting'
  })
  expect(status({ state: 'waiting', canCancel: false })).toEqual({
    text: 'Deletion waits for Docker'
  })
  expect(status({ state: 'waiting', canCancel: false }, 'microvm')?.text).toBe(
    'Deletion waits for VMs'
  )
  expect(status(needs({}))).toMatchObject({ mark: 'needs', text: 'Not deleted yet' })
})

test.each<[Deletion, string, DeletionStep[]]>([
  [{ state: 'working', canCancel: false }, 'Deleting first', []],
  [
    { state: 'waiting', canCancel: true },
    'The deletion waits for Docker',
    ['try-again', 'keep-session']
  ],
  [
    needs({ kind: 'changes', files: 2 }, true),
    'first was not deleted',
    ['keep-session', 'discard']
  ],
  [
    needs({ kind: 'changes', files: 2 }),
    'first is gone, but its worktree has something new',
    ['leave-folder', 'discard']
  ],
  [
    needs({ kind: 'project_missing' }),
    'The repository is not at its place',
    ['try-again', 'leave-folder']
  ],
  [needs({ kind: 'sandbox' }), 'The container could not be deleted', ['try-again']],
  [
    needs({ kind: 'sandbox' }, true),
    'The container could not be stopped',
    ['try-again', 'keep-session']
  ],
  [needs({ kind: 'worktree' }), 'The worktree could not be deleted', ['try-again', 'leave-folder']],
  [needs({ kind: 'files' }), 'Some files of the session could not be deleted', ['try-again']]
])('%o says "%s"', (deletion, title, steps) => {
  expect(deletionWords({ ...info, deletion })).toMatchObject({ title, steps })
})

test('says what would be lost, and shows what the program said', () => {
  const changes = needs({ kind: 'changes', files: 2, commits: 1, folder: '/w' }, true)
  expect(deletionWords({ ...info, deletion: changes })).toMatchObject({
    text: '2 files are not committed, 1 commit is on no branch, and would be lost.',
    folder: '/w'
  })
  expect(deletionWords({ ...info, deletion: needs({}) }).output).toBe('It said no.')
})
