import { expect, test } from 'vitest'
import { applyChange, mergeRows } from './live-list'

const list = {
  listId: 'l',
  revision: 3,
  rows: [
    { key: 'a', revision: 1 },
    { key: 'b', revision: 3 }
  ]
}

test('applies the change that follows', () => {
  const next = applyChange(list, {
    listId: 'l',
    previousRevision: 3,
    revision: 4,
    rows: [{ key: 'c', revision: 4 }],
    removed: ['a']
  })
  expect(next?.revision).toBe(4)
  expect(next?.rows.map(({ key }) => key)).toEqual(['b', 'c'])
})

test('ignores what it already has, and notices what it missed', () => {
  expect(applyChange(list, { listId: 'l', previousRevision: 1, revision: 2 })).toBe(list)
  expect(applyChange(list, { listId: 'l', previousRevision: 4, revision: 5 })).toBeUndefined()
  expect(applyChange(list, { listId: 'new', previousRevision: 3, revision: 4 })).toBeUndefined()
})

test('of a row that is there twice, the newer one stays', () => {
  const older = { key: 'b', revision: 2 }
  expect(mergeRows(list.rows, [older])).toEqual(list.rows)
  expect(mergeRows([older], list.rows)).toContainEqual({ key: 'b', revision: 3 })
})
