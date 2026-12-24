import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { createApiClient } from '../src/api/client.ts'
import { openEvents } from '../src/api/events.ts'
import { numberOf, UsageError } from './arguments.ts'
import type { CopyHandler } from './page-commands.ts'
import { ROOT } from './places.ts'

export const apiCommands: Record<string, CopyHandler> = {
  async api(copy, { arguments: [method, path, body] }, { note, write, signal }) {
    const { origin, token } = await copy.address()
    const response = await fetch(apiAddress(origin, path!), {
      method: method!.toUpperCase(),
      body,
      headers: {
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
        ...(body === undefined ? {} : { 'Content-Type': 'application/json' })
      },
      redirect: 'manual', // The token goes nowhere else.
      signal
    })
    note(`${response.status} ${response.statusText}`)
    if (response.body) for await (const bytes of response.body) write(bytes)
    if (response.status >= 400) throw new Error('The API refused the request.')
  },

  async events(copy, request, { note, say, signal }) {
    const seconds = numberOf(request, 'timeout', 10)
    const count = numberOf(request, 'count', Infinity)
    const { type } = request.options
    const over = AbortSignal.timeout(seconds * 1000)
    let seen = 0
    try {
      const client = createApiClient(await copy.address())
      const events = await openEvents(client, AbortSignal.any([signal, over]))
      note('listening')
      for await (const event of events) {
        if (type !== undefined && event.type !== type) continue
        say(JSON.stringify(event))
        if (++seen >= count) return
      }
      throw new Error('The API ended the stream.')
    } catch (error) {
      if (!over.aborted) throw error
      if (count !== Infinity)
        throw new Error(`Only ${seen} of ${count} events came in ${seconds} seconds.`, {
          cause: error
        })
    }
  }
}

/** The address of a route. Anything else would get the token too. */
export function apiAddress(origin: string, path: string): string {
  const address = new URL(path, origin)
  if (address.origin !== origin || !address.pathname.startsWith('/api/v1/'))
    throw new UsageError(`The path has to begin with /api/v1/, not "${path}".`)
  return address.href
}

/** Lists the routes that have the word in their method, path, or name. */
export function routes(word = ''): string {
  const { paths } = JSON.parse(readFileSync(join(ROOT, 'openapi/openapi.json'), 'utf8')) as {
    paths: Record<string, Record<string, { operationId?: string }>>
  }
  return Object.entries(paths)
    .flatMap(([path, methods]) =>
      Object.entries(methods).map(
        ([method, { operationId }]) => `${method.toUpperCase().padEnd(7)}${path}  ${operationId}`
      )
    )
    .filter((route) => route.toLowerCase().includes(word.toLowerCase()))
    .join('\n')
}
