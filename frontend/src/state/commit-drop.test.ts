import { expect, test } from 'vitest'
import { dropOf, edgeAt } from './commit-drop'

const commit = (sha: string) => ({ sha, subject: sha, body: '', files: [] })
const one = commit('one')
const two = commit('two')
const three = commit('three')
const commits = [one, two, three]

test('a commit goes onto another, and changes onto any', () => {
  expect(dropOf(commits, three, one, undefined)).toMatchObject({
    label: 'Squash into this commit',
    edit: { action: 'squash_into', commit: 'three', target: 'one' }
  })
  expect(dropOf(commits, 'files', two, 'newer')).toMatchObject({
    label: 'Fold into this commit',
    edit: { action: 'fold_into', commit: 'two' }
  })
  expect(dropOf(commits, two, two, undefined)).toBeUndefined()
})

// The list on the screen is three, two, one: the newest is at place 0.
test.each([
  [three, one, 'newer', 1],
  [three, one, 'older', 2],
  [one, three, 'newer', 0],
  [one, three, 'older', 1],
  [two, three, 'newer', 0],
  [two, one, 'older', 2]
] as const)('an edge says where %o goes', (lifted, on, edge, position) => {
  expect(dropOf(commits, lifted, on, edge)?.edit).toEqual({
    action: 'move',
    commit: lifted.sha,
    position
  })
})

test('an edge beside itself is no other place', () => {
  expect(dropOf(commits, two, three, 'older')?.edit.action).toBe('squash_into')
  expect(dropOf(commits, two, one, 'newer')?.edit.action).toBe('squash_into')
})

test('only the outer pixels of a row are an edge', () => {
  const row = { top: 100, height: 34 }
  expect([108, 109, 125, 126].map((y) => edgeAt(y, row))).toEqual([
    'newer',
    undefined,
    undefined,
    'older'
  ])
})
