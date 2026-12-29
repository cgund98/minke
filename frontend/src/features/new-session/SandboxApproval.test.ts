import { render, screen } from '@testing-library/svelte'
import { expect, test, vi } from 'vitest'
import type { SandboxConfig } from '../../state/workspace.svelte'
import SandboxApproval from './SandboxApproval.svelte'

const config = (settings: SandboxConfig['settings']) =>
  ({
    path: '/work/.minke/sandbox.toml',
    exists: true,
    approved: false,
    revision: 'r1',
    settings,
    defaults: { runtime: 'docker', image: 'default:1', vmImage: 'vm:1', memoryMb: 4096, cpus: 2 }
  }) as unknown as SandboxConfig

const props = { onapprove: vi.fn(), onreload: vi.fn() }

test('shows the agent folders that a repository names, since Claude follows their files', () => {
  render(SandboxApproval, {
    ...props,
    config: config({ agents: ['.agents/agents'] }),
    runtime: 'docker'
  })
  expect(screen.getByText('Agents')).toBeTruthy()
  expect(screen.getByText('.agents/agents')).toBeTruthy()
})

test('a session on this computer mounts nothing, so it lists no agent folders', () => {
  render(SandboxApproval, {
    ...props,
    config: config({ agents: ['.agents/agents'] }),
    runtime: 'host'
  })
  expect(screen.queryByText('Agents')).toBeNull()
  expect(screen.queryByText('.agents/agents')).toBeNull()
})
