// The command that people and agents type. It passes it on to process.ts.
import { execFileSync, spawn } from 'node:child_process'
import { closeSync, mkdirSync, openSync, readFileSync } from 'node:fs'
import { rm } from 'node:fs/promises'
import type { Socket } from 'node:net'
import { setTimeout as wait } from 'node:timers/promises'
import { fileURLToPath } from 'node:url'
import { help, numberOf, parse, UsageError, type Request } from './arguments.ts'
import {
  BACKGROUND_LOG,
  connectToBackground,
  recordedProcess,
  recordFile,
  STATE,
  type BackgroundProcess
} from './places.ts'
import { line, readLines, type Answer } from './protocol.ts'

const PROCESS = fileURLToPath(new URL('process.ts', import.meta.url))
/** How long "app down" waits, before it ends the process by force. */
const STOPPING = 15_000

try {
  process.exitCode = await main(parse(process.argv.slice(2), process.cwd()))
} catch (error) {
  console.error(error instanceof Error ? error.message : error)
  process.exitCode = error instanceof UsageError ? 2 : 1
}

async function main(request: Request): Promise<number> {
  const { command, arguments: args } = request
  if (command === 'help') {
    console.log(help())
    return 0
  }
  if (command === 'api' && args.length < 2) {
    const { routes } = await import('./api-commands.ts')
    console.log(routes(args[0]))
    return 0
  }
  if (command === 'frames') {
    const { saveFrames } = await import('./frames.ts')
    console.log((await saveFrames(args[0]!, Math.ceil(numberOf(request, 'count', 6)))).join('\n'))
    return 0
  }
  if (command === 'api' && args[2]) args[2] = body(args[2])

  if (command === 'down') return down(request)
  const socket = (await connectToBackground()) ?? (command === 'up' ? await start() : undefined)
  if (!socket) throw new Error('Not running. Start it with "app up".')
  return ask(socket, request)
}

/** Reads the body of a request: JSON, "@" and a file, or "-" for stdin. */
function body(given: string): string {
  if (given === '-') return readFileSync(0, 'utf8')
  return given.startsWith('@') ? readFileSync(given.slice(1), 'utf8') : given
}

/** Starts the process, and waits until it answers. */
async function start(): Promise<Socket> {
  mkdirSync(STATE, { recursive: true })
  const log = openSync(BACKGROUND_LOG, 'w')
  const child = spawn(process.execPath, [PROCESS], {
    detached: true,
    stdio: ['ignore', log, log]
  })
  closeSync(log)
  let failed = false
  child.on('exit', (code) => (failed = code !== 0))
  child.on('error', () => (failed = true))
  child.unref()
  for (let tries = 0; tries < 300 && !failed; tries++) {
    const socket = await connectToBackground()
    if (socket) return socket
    await wait(100)
  }
  throw new Error(`It did not start:\n${readFileSync(BACKGROUND_LOG, 'utf8')}`)
}

/** Sends the request and prints what comes back. Returns the exit code. */
async function ask(socket: Socket, request: Request): Promise<number> {
  socket.on('error', () => {})
  socket.write(line(request))
  for await (const message of readLines(socket)) {
    const answer = message as Answer
    if ('exit' in answer) return answer.exit
    process[answer.to].write(Buffer.from(answer.base64, 'base64'))
  }
  throw new Error(`The process behind the commands has ended. Its log is ${BACKGROUND_LOG}`)
}

async function down(request: Request): Promise<number> {
  const recorded = recordedProcess()
  if (!recorded || !isAlive(recorded)) {
    console.log('not running')
    return 0
  }
  const socket = await connectToBackground()
  const tooLong = wait(STOPPING, undefined, { ref: false })
  const exit = socket && (await Promise.race([ask(socket, request), tooLong]))
  if (exit !== undefined) return exit

  console.error('It did not stop in 15 seconds. Ending it by force.')
  socket?.destroy()
  // The API and the browser end by themselves, when their connection to it closes.
  if (isAlive(recorded)) process.kill(recorded.pid, 'SIGKILL')
  await rm(recordFile(), { force: true })
  return 0
}

/** Whether the process still runs. Its ID can belong to another by now. */
function isAlive({ pid }: BackgroundProcess): boolean {
  try {
    return execFileSync('ps', ['-ww', '-o', 'command=', '-p', String(pid)], {
      encoding: 'utf8'
    }).includes(PROCESS)
  } catch {
    return false
  }
}
