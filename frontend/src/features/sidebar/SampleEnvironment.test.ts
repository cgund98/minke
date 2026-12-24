import { render, screen } from '@testing-library/svelte'
import { expect, test } from 'vitest'
import type { Condition } from '../../state/environment.svelte'
import { SampleWorkspace } from '../../mock/workspace.svelte'
import SampleEnvironment from './SampleEnvironment.svelte'

test.each<[Condition, string, string | undefined]>([
  ['running', 'Running in a container', 'Restart'],
  ['setup', 'Container is being set up', undefined],
  ['starting', 'Container is starting', undefined],
  ['stopped', 'Container stopped', 'Start'],
  ['failed', 'Setup failed', 'Try again'],
  ['crashed', 'Container ran out of memory', 'Start again'],
  ['offline', 'Docker is not running', 'Check again']
])('%s says so, and offers what helps', (condition, words, button) => {
  const workspace = new SampleWorkspace()
  const session = workspace.find('harbor-api/HAR-142')!
  session.environment.condition = condition
  render(SampleEnvironment, { workspace, session })

  expect(screen.getByRole('status').textContent).toContain(words)
  const buttons = ['Restart', 'Start', 'Try again', 'Start again', 'Check again']
  expect(buttons.filter((name) => screen.queryByRole('button', { name }))).toEqual(
    button ? [button] : []
  )
  expect(!!screen.queryByRole('region', { name: 'Setup log' })).toBe(condition === 'failed')
})
