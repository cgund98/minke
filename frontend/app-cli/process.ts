// The process behind the commands. It keeps a copy of Minke and its page between them.
// main.ts starts it, and it ends with "app down" or after half an hour without a command.
import { readFileSync } from 'node:fs'
import { mkdir, rm, writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import { setTimeout as wait } from 'node:timers/promises'
import { apiCommands } from './api-commands.ts'
import { AppCopy } from './app-copy.ts'
import { numberOf } from './arguments.ts'
import { Background, withLock, type Handler } from './background.ts'
import { pageCommands } from './page-commands.ts'
import { connectToBackground, newSocketPath, recordFile, STATE } from './places.ts'
import { Problems } from './problems.ts'
import { scriptCommands } from './script.ts'
import { shellCommands } from './shell-commands.ts'

const IDLE_TIME = 30 * 60_000

const problems = new Problems()
const copyCommands = { ...pageCommands, ...apiCommands, ...shellCommands, ...scriptCommands }
let copy: AppCopy | undefined

const ownCommands: Record<string, Handler> = {
  async up({ options }, { say }) {
    const attach = options.attach === true
    if (copy) {
      if (options.headed || copy.attached !== attach)
        throw new Error('A copy runs already, started in another way. Run "app down" first.')
      say(`already running\n${describe(copy)}`)
      return
    }
    try {
      copy = await AppCopy.start(problems, { headed: options.headed === true, attach })
    } catch (error) {
      setImmediate(() => void stop()) // Without a copy, the process has no use.
      throw error
    }
    say(describe(copy))
  },

  async restart() {
    if (running().attached) throw new Error('Run "make up" again: this copy belongs to it.')
    await running().restartApi()
  },

  async status(_, { say }) {
    say(describe(running()))
  },

  async log(request, { say }) {
    const lines = readFileSync(running().logFile, 'utf8').trimEnd().split('\n')
    say(lines.slice(-numberOf(request, 'lines', 50)).join('\n'))
  },

  async down(_, { say }) {
    const recording = copy?.recording.file
    await shutDown()
    if (recording) say(`the recording was stopped: ${recording}`)
    setImmediate(() => void stop())
  }
}

const background = new Background(
  async (request, output) => {
    const own = ownCommands[request.command]
    if (own) await own(request, output)
    else await copyCommands[request.command]!(running(), request, output)
  },
  problems,
  IDLE_TIME,
  () => void stop()
)

function running(): AppCopy {
  if (!copy) throw new Error('The copy is not running yet, or not any more.')
  return copy
}

function describe(copy: AppCopy): string {
  const recording = copy.recording.file
  return [
    `UI      ${copy.origin}`,
    `log     ${copy.logFile}`,
    ...(copy.attached ? ['agent   the real one, of "make up"'] : ['agent   fake']),
    ...(recording ? [`recording to ${recording}`] : [])
  ].join('\n')
}

let shuttingDown: Promise<void> | undefined
/** Ends the copy and gives the socket back, so that another process can start. */
function shutDown(): Promise<void> {
  shuttingDown ??= (async () => {
    void background.stop()
    try {
      await copy?.close()
    } finally {
      copy = undefined
      await rm(recordFile(), { force: true })
    }
  })()
  return shuttingDown
}

async function stop(): Promise<void> {
  await shutDown().catch((error) => console.error(error))
  // The answers still have to arrive, but nobody has to wait for a client that hangs.
  await Promise.race([background.stop(), wait(3000)])
  process.exit()
}

await mkdir(STATE, { recursive: true })
const isFirst = await withLock(join(STATE, 'lock'), async () => {
  const other = await connectToBackground()
  other?.destroy()
  if (other) return false
  const socket = newSocketPath()
  await rm(socket, { force: true }) // Of a process that was killed.
  await background.listen(socket)
  await writeFile(recordFile(), JSON.stringify({ pid: process.pid, socket }))
  return true
})
if (!isFirst) process.exit()

process.on('SIGINT', () => void stop())
process.on('SIGTERM', () => void stop())
