import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { createApiClient } from '../api/client'
import type { Schemas } from '../api/events'
import { footOf } from './branch-steps'
import { LiveBranch } from './live-branch.svelte'

type State = Schemas['CodeReviewState']

const REVIEW: Schemas['CodeReview'] = {
  number: 12,
  reference: '#12',
  title: 'Retry',
  url: 'https://github.com/acme/app/pull/12',
  draft: false,
  base: 'main',
  head: 'h1',
  status: 'open',
  decision: 'none'
}
const state = (more: Partial<State> = {}): State => ({
  availability: 'ready',
  host: { name: 'GitHub' },
  codeReview: REVIEW,
  checks: { running: 0, passed: 2, failed: 0, waiting: false, failing: [] },
  feedback: [],
  draftText: { title: 'Retry', body: 'Why' },
  baseMissing: false,
  ...more
})
const item = (id: string, more: Partial<Schemas['ReviewFeedback']> = {}) => ({
  id,
  kind: 'comment' as const,
  from: 'priya',
  at: '2026-01-01T00:00:00Z',
  text: 'Why?',
  outside: false,
  sent: false,
  ...more
})
const pushed: Schemas['BranchState'] = {
  name: 'first',
  base: 'main',
  baseExists: true,
  baseOnOrigin: true,
  behind: [],
  behindCount: 0,
  head: 'h1',
  origin: 'h1',
  hasOrigin: true,
  files: [],
  commits: [
    { sha: 'h1', subject: 'Retry', body: '', author: 'Me', ours: true, ahead: false, files: [] }
  ],
  replaced: [],
  theirs: [],
  canRewrite: true,
  canReword: true,
  canChange: true,
  pauseLost: false,
  commitDraft: { subject: '', body: '' },
  squashDraft: { subject: '', body: '' },
  agentWorks: false
}

let review: { status?: number; body: unknown }
let sent: { path: string; body: Record<string, unknown> }[]
let branch: LiveBranch
/** Set to let the next reads wait. They answer that there is no code review. */
let held: Promise<void> | undefined
let waiting: number

beforeEach(() => {
  review = { body: state() }
  sent = []
  held = undefined
  waiting = 0
  vi.stubGlobal('fetch', async (input: Request) => {
    const path = new URL(input.url).pathname.replace('/api/v1/sessions/s1/', '')
    if (input.method === 'POST') sent.push({ path, body: await input.json() })
    if (path === 'branch') return Response.json(pushed)
    if (held && input.method === 'GET') {
      waiting++
      await held
      return Response.json(state({ codeReview: undefined }))
    }
    return Response.json(review.body, { status: review.status ?? 200 })
  })
  branch = new LiveBranch('first', 'main', {
    client: createApiClient({ origin: 'http://127.0.0.1:5000', token: 'secret' }),
    sessionId: 's1',
    working: false,
    tell: () => {},
    branches: async () => []
  })
})
afterEach(() => {
  branch.leave()
  vi.unstubAllGlobals()
})

async function load(more?: Partial<State>) {
  if (more) review = { body: state(more) }
  await branch.load()
  await branch.codeReview.load()
}

test('is ready for the host when nothing is left to do, also without required reviews', async () => {
  await load()
  expect(branch.rest).toEqual({
    kind: 'ready',
    reference: '#12',
    host: 'GitHub',
    approved: false
  })
  await load({ codeReview: { ...REVIEW, decision: 'awaited' } })
  expect(branch.rest.kind).toBe('review')
  await load({ checks: { running: 0, passed: 0, failed: 0, waiting: true, failing: [] } })
  expect(branch.rest.kind).toBe('review')
})

test('leaves out what strangers wrote, until the person ticks it', async () => {
  await load({ feedback: [item('ours'), item('stranger', { outside: true })] })
  expect([...branch.skipped]).toEqual(['stranger'])
  branch.skipped.delete('stranger')
  await branch.codeReview.load()
  expect([...branch.skipped]).toEqual([])
})

test('creates one for what is on the screen, and keeps the text until that works', async () => {
  await load({ codeReview: undefined })
  branch.typed.review = { subject: 'Retry deliveries' }
  review = {
    status: 409,
    body: { type: 'https://x/problems.md#review-host-refused', detail: 'No.', status: 409 }
  }
  const text = { ...branch.messageOf('review'), draft: true }
  expect(await branch.ship({ review: text })).toBe(false)
  expect(branch.problem).toMatchObject({ kind: 'failed', message: 'No.' })
  expect(branch.typed.review).toEqual({ subject: 'Retry deliveries' })

  review = { body: state() }
  expect(await branch.ship({ review: text })).toBe(true)
  expect(sent.at(-1)).toEqual({
    path: 'code-review',
    body: {
      title: 'Retry deliveries',
      body: 'Why',
      draft: true,
      expected: { head: 'h1', origin: 'h1' }
    }
  })
  expect(branch.review?.reference).toBe('#12')
  expect(branch.typed.review).toBeUndefined()
})

test('says what is missing before one can be created', async () => {
  await load({ codeReview: undefined, baseMissing: true })
  expect(footOf(branch)).toMatchObject({ main: { label: 'Create review', disabled: true } })
  const host = { name: 'GitHub', hint: 'Sign in.' }
  await load({ codeReview: undefined, availability: 'signed_out', host })
  expect(branch.reviewHint).toBe('Sign in.')
  expect(footOf(branch)).toBeUndefined()
})

test('an answer that was read while one was created does not hide it', async () => {
  await load({ codeReview: undefined })
  let answerOld = () => {}
  held = new Promise((done) => (answerOld = done))
  const reading = branch.codeReview.load()
  await vi.waitFor(() => expect(waiting).toBe(1))
  review = { body: state() }
  const creating = branch.ship({ review: { subject: 'Retry', body: '', draft: false } })
  // Begins after the creation, and ends after it too.
  const late = branch.codeReview.load()
  await vi.waitFor(() => expect(waiting).toBe(2))
  expect(await creating).toBe(true)
  answerOld()
  await Promise.all([reading, late])
  expect(branch.review?.reference).toBe('#12')
})

test('the reason why sending failed stays on the screen', async () => {
  vi.stubGlobal('fetch', async (input: Request) => {
    if (input.method === 'POST')
      return Response.json(
        { type: 'https://x/p#worktree-in-use', detail: 'No.', status: 409 },
        { status: 409 }
      )
    await new Promise((done) => setTimeout(done, 20))
    return Response.json(state({ feedback: [item('a')] }))
  })
  const mine = new LiveBranch('first', 'main', {
    client: createApiClient({ origin: 'http://127.0.0.1:5000', token: 'secret' }),
    sessionId: 's1',
    working: false,
    tell: () => {},
    branches: async () => []
  })
  await mine.codeReview.load()
  await mine.codeReview.send(['a'])
  const first = mine.codeReview.problem
  await new Promise((done) => setTimeout(done, 60))
  expect([first, mine.codeReview.problem]).toEqual(['No.', 'No.'])
})

test('feedback goes out once, however often it is asked for', async () => {
  let sent = 0
  vi.stubGlobal('fetch', async (input: Request) => {
    if (input.method === 'POST') sent++
    await new Promise((done) => setTimeout(done, 5))
    return Response.json(state({ feedback: [item('a')] }))
  })
  const mine = new LiveBranch('first', 'main', {
    client: createApiClient({ origin: 'http://127.0.0.1:5000', token: 'secret' }),
    sessionId: 's1',
    working: false,
    tell: () => {},
    branches: async () => []
  })
  await mine.codeReview.load()
  const first = mine.codeReview.send(['a'])
  expect(mine.codeReview.sending).toBe(true)
  await Promise.all([first, mine.codeReview.send(['a'])])
  expect([sent, mine.codeReview.sending]).toEqual([1, false])
})
