import { createHash } from 'node:crypto'
import { chmodSync, mkdirSync, readFileSync } from 'node:fs'
import { connect, type Socket } from 'node:net'
import { homedir } from 'node:os'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'

export const ROOT = fileURLToPath(new URL('../..', import.meta.url))
export const FRONTEND = join(ROOT, 'frontend')
/** The state of "make up". */
export const STACK = join(ROOT, '.stack')
/** Everything of the app CLI, except for its socket. Tests use another. */
export const STATE = process.env.MINKE_APP_CLI_STATE ?? join(STACK, 'app')
export const BACKGROUND_LOG = join(STATE, 'background.log')

const RECORD = join(STATE, 'process.json')

/** The background process, as it wrote itself down. */
export interface BackgroundProcess {
  pid: number
  socket: string
}

export const recordFile = (): string => RECORD

export function recordedProcess(): BackgroundProcess | undefined {
  try {
    return JSON.parse(readFileSync(RECORD, 'utf8')) as BackgroundProcess
  } catch {
    return undefined
  }
}

/**
 * A path for a socket, which only this user can open. It is not in STATE: a system allows about 100
 * characters, and a worktree's path can be longer. Clients read it from the record, because TMPDIR
 * can differ between the shells of an agent.
 */
export function newSocketPath(): string {
  const folder = process.env.TMPDIR
    ? join(process.env.TMPDIR, `minke-app-${process.getuid?.() ?? 0}`)
    : join(homedir(), '.minke', 'run')
  mkdirSync(folder, { recursive: true, mode: 0o700 })
  chmodSync(folder, 0o700) // Fails if it is somebody else's.
  return join(folder, `${createHash('sha256').update(STATE).digest('hex').slice(0, 12)}.sock`)
}

/** Connects to the background process. Nothing if there is none. */
export async function connectToBackground(): Promise<Socket | undefined> {
  const recorded = recordedProcess()
  if (!recorded) return undefined
  return new Promise((resolve) => {
    const socket = connect(recorded.socket)
    socket.once('connect', () => resolve(socket))
    socket.once('error', () => resolve(undefined))
  })
}
