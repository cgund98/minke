import { expect, test } from 'vitest'
import type { Schemas } from '../api/events'
import { liveStatus } from './status'

const base = { id: 's', since: '2026-01-01T00:00:00Z' }

test.each<[Partial<Schemas['SessionSummary']>, string, string?]>([
  [{ status: 'setting_up', activity: 'Starting the sandbox' }, 'Starting the sandbox', 'working'],
  [{ status: 'needs_you', openRequests: 1 }, 'Waiting for your answer', 'needs'],
  [{ status: 'needs_you', hold: 'start_failed' }, 'Claude Code could not start', 'needs'],
  [{ status: 'needs_you', hold: 'setup_failed' }, 'The sandbox could not start', 'needs'],
  [{ status: 'needs_you' }, 'Message not delivered', 'needs'],
  [{ status: 'needs_you', hold: 'turn_failed', problem: 'busy' }, 'Stopped, servers busy', 'needs'],
  [{ status: 'working', retrying: true }, 'Trying again', 'working'],
  [{ status: 'stopped', hold: 'minke_quit' }, 'Stopped'],
  [{ status: 'stopped' }, 'Idle']
])('%o reads "%s"', (summary, text, mark) => {
  expect(liveStatus({ ...base, status: 'idle', ...summary })).toMatchObject({ text })
  expect(liveStatus({ ...base, status: 'idle', ...summary }).mark).toBe(mark)
})
