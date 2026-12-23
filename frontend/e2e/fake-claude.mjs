#!/usr/bin/env node
// Speaks as much of the CLI's protocol as the tests need, and writes a transcript as the CLI does.
// The first word of a message says what to do:
//
//   say …  answers with the rest
//   ask    asks for approval to run a command, then says "Done"
//   hang   works until it is interrupted
//   busy   fails because Claude's servers are busy
//   limit  fails because of a usage limit, which ends in an hour
//   retry  says that it tries a failed request again, and works until it is interrupted
//   crash  ends in the middle of its turn
//
// backend/tests/api/fake_claude_test.go does the same for the API tests, without the failures: change
// both together.
import { randomUUID } from 'node:crypto'
import { appendFileSync, mkdirSync } from 'node:fs'
import { join } from 'node:path'
import { createInterface } from 'node:readline'

const folder = join(process.env.CLAUDE_CONFIG_DIR, 'projects', '-some-folder')
mkdirSync(folder, { recursive: true })
const transcript = join(folder, `${process.argv.at(-1)}.jsonl`)
let parentUuid = ''
let asked = ''

const say = (line) => process.stdout.write(`${JSON.stringify(line)}\n`)

/** Puts an entry into the stream and the transcript. */
function write(type, message, uuid = randomUUID(), more = {}) {
  const entry = { ...more, type, uuid, message, timestamp: new Date().toISOString(), parentUuid }
  parentUuid = uuid
  say(entry)
  appendFileSync(transcript, `${JSON.stringify(entry)}\n`)
}

const end = (reason) => say({ type: 'result', subtype: 'success', terminal_reason: reason })

function answer(text) {
  const id = randomUUID()
  say({ type: 'stream_event', event: { type: 'message_start', message: { id } } })
  write('assistant', { id, stop_reason: 'end_turn', content: [{ type: 'text', text }] })
  end('completed')
}

/** Ends the turn as the CLI does when a request to the model has failed for good. */
function fail(error, text) {
  write('assistant', { id: randomUUID(), content: [{ type: 'text', text }] }, undefined, {
    error,
    isApiErrorMessage: true
  })
  end('api_error')
}

function start(uuid, text) {
  say({ type: 'command_lifecycle', state: 'started' })
  write('user', { content: text }, uuid)
  const [word, ...rest] = text.split(' ')
  if (word === 'hang') return
  if (word === 'busy') return fail('overloaded', 'API Error: Repeated 529 Overloaded errors.')
  if (word === 'limit') {
    const resetsAt = Math.floor(Date.now() / 1000) + 3600
    say({ type: 'rate_limit_event', rate_limit_info: { status: 'rejected', resetsAt } })
    return fail('rate_limit', "You've hit your limit.")
  }
  if (word === 'retry') {
    const attempts = { attempt: 3, max_retries: 10, retry_delay_ms: 60_000 }
    return say({ type: 'system', subtype: 'api_retry', error: 'overloaded', ...attempts })
  }
  if (word === 'crash') {
    process.stderr.write('Error: EIO: i/o error, read\n', () => process.exit(1))
    return
  }
  if (word !== 'ask') return answer(rest.join(' '))
  asked = randomUUID()
  const input = { command: 'make' }
  write('assistant', {
    id: randomUUID(),
    stop_reason: 'tool_use',
    content: [{ type: 'tool_use', id: asked, name: 'Bash', input }]
  })
  const request = { subtype: 'can_use_tool', tool_name: 'Bash', tool_use_id: asked, input }
  say({ type: 'control_request', request_id: randomUUID(), request })
}

createInterface(process.stdin).on('line', (text) => {
  const line = JSON.parse(text)
  if (line.type === 'user') start(line.uuid, line.message.content)
  if (line.type === 'control_request') {
    const models = [
      { value: 'opus', displayName: 'Opus', supportedEffortLevels: ['low', 'high'] },
      { value: 'haiku', displayName: 'Haiku' }
    ]
    const response = { subtype: 'success', request_id: line.request_id, response: { models } }
    say({ type: 'control_response', response })
    if (line.request.subtype === 'interrupt') {
      write('user', { content: '[Request interrupted by user]' })
      end('aborted_streaming')
    }
  }
  if (line.type === 'control_response') {
    const content = line.response.response.behavior === 'allow' ? 'ran' : 'denied'
    write('user', { content: [{ type: 'tool_result', tool_use_id: asked, content }] })
    answer('Done')
  }
})
