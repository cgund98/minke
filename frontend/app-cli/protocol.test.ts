import { expect, test } from 'vitest'
import { line, readLines } from './protocol'

test('reads lines that arrive in pieces, also within a letter', async () => {
  const bytes = Buffer.from(line({ text: 'größer\n' }) + line({ exit: 0 }))
  async function* pieces() {
    for (const byte of bytes) yield Buffer.from([byte])
  }
  const messages = []
  for await (const message of readLines(pieces())) messages.push(message)
  expect(messages).toEqual([{ text: 'größer\n' }, { exit: 0 }])
})
