import { expect, test } from 'vitest'
import { projectNames } from './project-names'

test('two folders with the same name are told apart, and the older one keeps its name', () => {
  const project = (id: string, folder: string, createdAt: string) => ({
    id,
    name: folder.split('/').pop()!,
    folder,
    createdAt
  })
  const names = projectNames([
    project('4', '/b/work/app', '2026-01-04'),
    project('3', '/a/work/app', '2026-01-03'),
    project('1', '/home/app', '2026-01-01'),
    project('2', '/home/other', '2026-01-02')
  ])

  expect(Object.fromEntries(names)).toEqual({
    1: 'app',
    2: 'other',
    3: 'app (work)',
    4: 'app (b/work)'
  })
})
