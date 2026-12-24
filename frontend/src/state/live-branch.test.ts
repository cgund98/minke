import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { createApiClient } from '../api/client'
import type { Schemas } from '../api/events'
import { footOf } from './branch-steps'
import { LiveBranch } from './live-branch.svelte'

type State = Schemas['BranchState']
type Body = Partial<Schemas['BranchSteps']>

const commit = (sha: string, more: Partial<Schemas['BranchCommit']> = {}) => ({
  sha,
  subject: `Subject of ${sha}`,
  body: '',
  author: 'Me',
  ours: true,
  ahead: true,
  files: [],
  ...more
})
const file = (path: string) => ({ path, added: 1, removed: 0, binary: false })
const state = (more: Partial<State> = {}): State => ({
  name: 'first',
  base: 'main',
  baseExists: true,
  head: 'h1',
  hasOrigin: true,
  files: [],
  commits: [],
  replaced: [],
  theirs: [],
  canRewrite: true,
  canReword: true,
  commitDraft: { subject: 'Update a', body: '' },
  squashDraft: { subject: 'All of it', body: '- a' },
  agentWorks: false,
  ...more
})

/** What the API answers, in order. The last answer stays. */
let answers: { status?: number; body: unknown }[]
let sent: { path: string; body: Body }[]
let working: boolean
let told: string[]
let branch: LiveBranch

beforeEach(() => {
  answers = [{ body: state() }]
  sent = []
  working = false
  told = []
  vi.stubGlobal('fetch', async (input: Request) => {
    const path = new URL(input.url).pathname.replace('/api/v1/sessions/s1/', '')
    if (input.method === 'POST') sent.push({ path, body: (await input.json()) as Body })
    const { status = 200, body } = answers.length > 1 ? answers.shift()! : answers[0]!
    return Response.json(body, { status })
  })
  const client = createApiClient({ origin: 'http://127.0.0.1:5000', token: 'secret' })
  branch = new LiveBranch('first', 'main', {
    client,
    sessionId: 's1',
    get working() {
      return working
    },
    tell: (text) => void told.push(text)
  })
})
afterEach(() => {
  branch.leave()
  vi.unstubAllGlobals()
})

async function read(more: Partial<State>, ...next: typeof answers) {
  answers = [{ body: state(more) }, ...next]
  await branch.load()
}

test('puts the oldest commit first, and knows what a push replaces', async () => {
  await read({
    origin: 'o1',
    commits: [commit('new'), commit('old', { ahead: false })],
    replaced: [commit('gone')]
  })
  expect(branch.commits.map(({ sha }) => sha)).toEqual(['old', 'new'])
  expect(branch.unpushed.map(({ sha }) => sha)).toEqual(['new'])
  expect(branch.replaced.map(({ sha }) => sha)).toEqual(['gone'])
  expect(footOf(branch)).toMatchObject({ main: { label: 'Force push' } })
})

test('sends what was on the screen, with the message that was typed', async () => {
  await read({ files: [file('a')], origin: 'o1' }, { body: state({ head: 'h2' }) })
  branch.typed.add = { subject: 'Mine' }

  expect(await branch.ship({ shape: 'add', push: true })).toBe(true)

  expect(sent).toEqual([
    {
      path: 'branch/steps',
      body: {
        shape: 'commit',
        message: { subject: 'Mine', body: '' },
        push: 'normal',
        expected: { head: 'h1', origin: 'o1' }
      }
    }
  ])
  expect(branch.typed).toEqual({})
})

test('squashing what is on origin is a force push, and a new commit on top is not', async () => {
  const pushed = { origin: 'o1', files: [file('a')], commits: [commit('c', { ahead: false })] }
  await read(pushed)
  await branch.ship({ shape: 'one', push: true })
  await branch.ship({ shape: 'add', push: true })
  expect(sent.map(({ body }) => body.push)).toEqual(['force', 'normal'])
})

test('without the hook does only what the hook has stopped', async () => {
  const hook = (kind: 'commit_hook' | 'push_hook') => ({ kind, message: 'Stopped', output: 'no' })
  await read(
    { files: [file('a')] },
    { body: state({ files: [file('a')], problem: hook('commit_hook') }) }
  )
  await branch.ship({ shape: 'add', push: true })
  expect(branch.problem).toEqual({ kind: 'hook', output: 'no', push: false })
  answers = [{ body: state({ commits: [commit('c')], problem: hook('push_hook') }) }]
  await branch.skipHook()
  await branch.skipHook()

  expect(sent.slice(1).map(({ body }) => [body.shape, body.push, body.skipHooks])).toEqual([
    ['commit', 'normal', true],
    [undefined, 'normal', true]
  ])
  branch.askToFix()
  expect(told[0]).toContain('A hook stopped the push')
})

test('a refused step shows what is there now, and why', async () => {
  await read(
    { files: [file('a')] },
    { status: 409, body: { detail: 'the branch has changed' } },
    { body: state({ head: 'h9', commits: [commit('theirs')] }) }
  )
  expect(await branch.ship({ shape: 'add' })).toBe(false)
  expect(branch.commits).toHaveLength(1)
  expect(branch.problem).toEqual({ kind: 'failed', message: 'The branch has changed.' })
})

test('does nothing while Claude works, or on another branch', async () => {
  await read({ files: [file('a')] })
  working = true
  expect(branch.locked).toBe(true)
  await branch.ship({ shape: 'add' })
  working = false
  await read({ blocked: 'The worktree is on other, not on first.' })
  await branch.ship({ push: true })
  expect(sent).toEqual([])
})

test('keeps what was typed until a commit has used it', async () => {
  const problem = { kind: 'push', message: 'No network', output: '' } as const
  await read(
    { files: [file('a')], commits: [commit('c')], undoable: 'squash' },
    { body: state({ files: [file('a')] }) }
  )
  branch.typed = { add: { subject: 'Next' }, one: { subject: 'All' } }
  await branch.undo()
  await branch.ship({ push: true })
  expect(branch.typed).toEqual({ add: { subject: 'Next' }, one: { subject: 'All' } })

  // The commit is made, although the push after it was stopped.
  answers = [{ body: state({ head: 'h2', problem }) }]
  await branch.ship({ shape: 'add', push: true })
  expect(branch.typed).toEqual({ one: { subject: 'All' } })
})
