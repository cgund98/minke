import { expect, test } from 'vitest'
import { SampleWorkspace } from './workspace.svelte'
import { readFile, treeOf } from './files'

const session = new SampleWorkspace().find('harbor-api/HAR-142')!

test('the tree has folders first, and files the session added', () => {
  const tree = treeOf(session)
  expect(tree.map(({ name }) => name)).toEqual([
    'docs',
    'migrations',
    'src',
    'test',
    'package.json',
    'README.md'
  ])
  const src = tree[2]!.entries!
  expect(src.map(({ name }) => name)).toEqual(['cli', 'jobs', 'webhooks'])
  expect(src[0]!.entries![0]!.path).toBe('src/cli/replay-failed.ts')
})

test('a changed file marks its edits with the lines they replaced', () => {
  const file = readFile(session, 'src/webhooks/deliver.ts')
  if (file.kind !== 'text') throw new Error(file.kind)

  expect(file.edits[0]).toEqual({ from: 4, count: 2, was: ['import { logger } from "../logger";'] })
  expect(file.lines[3]).toBe('import { queue } from "../jobs/queue";')
  expect(file.lines.some((line) => line.includes('webhook failed'))).toBe(false)
})

test('a new file has no marks', () => {
  expect(readFile(session, 'src/webhooks/retry.ts')).toMatchObject({ kind: 'text', edits: [] })
})

test('tells a file that is gone from one without sample contents', () => {
  expect(readFile(session, 'src/gone.ts').kind).toBe('missing')
  expect(readFile(session, 'package.json').kind).toBe('unknown')
})
