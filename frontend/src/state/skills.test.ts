import { expect, test } from 'vitest'
import { findSkills, hintOf, slashed, type Skill } from './skills'

const skill = (name: string, group: Skill['group'], description = ''): Skill => ({
  name,
  group,
  description,
  available: true,
  hasFile: true,
  problems: [],
  warnings: []
})
const all = [
  skill('tidy', 'yours', 'Cleans up'),
  skill('write-pr', 'project', 'Writes a pull request'),
  skill('pr-check', 'project', 'Looks at a PR'),
  skill('deploy', 'yours', 'Puts the tidy build live')
]

test('the list is grouped, the project first', () => {
  expect(findSkills(all, '').map(({ name }) => name)).toEqual([
    'write-pr',
    'pr-check',
    'tidy',
    'deploy'
  ])
})

test('a search ranks names that start with the words, then names that hold them, then descriptions', () => {
  expect(findSkills(all, 'pr').map(({ name }) => name)).toEqual(['pr-check', 'write-pr'])
  expect(findSkills(all, 'tidy').map(({ name }) => name)).toEqual(['tidy', 'deploy'])
  expect(findSkills(all, 'nothing')).toEqual([])
})

test('only a slash and a name at the start make a command', () => {
  expect(slashed('/write-pr')).toEqual({ name: 'write-pr', rest: undefined })
  expect(slashed('/write-pr for the fix\nand more')).toEqual({
    name: 'write-pr',
    rest: 'for the fix\nand more'
  })
  expect(slashed('/')).toEqual({ name: '', rest: undefined })
  expect(slashed('/etc/hosts is odd')).toBeUndefined()
  expect(slashed('see /write-pr')).toBeUndefined()
})

test('the box says what to add', () => {
  expect(hintOf(undefined)).toBe('Message Claude…')
  expect(hintOf({ ...all[0]!, argumentHint: '[what]' })).toBe('[what]')
  expect(hintOf(all[0])).toBe('Add anything Claude should know')
})
