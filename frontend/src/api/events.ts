import type { ApiClient } from './client'
import type { components, paths } from './schema'

type Frames =
  paths['/api/v1/events/stream']['get']['responses'][200]['content']['text/event-stream']
/** Any event of the API, told apart by its `type`. */
export type ApiEvent = Frames[number]['data']

export type Schemas = components['schemas']

/**
 * Opens the stream of all events. EventSource cannot send the token, so this uses fetch. Once it
 * returns, nothing that happens is missed.
 */
export async function openEvents(
  client: ApiClient,
  signal: AbortSignal
): Promise<AsyncGenerator<ApiEvent>> {
  const { data, response } = await client.GET('/api/v1/events/stream', {
    parseAs: 'stream',
    signal
  })
  if (!data) throw new Error(`The event stream answered with status ${response.status}.`)
  return readEvents(data)
}

export async function* readEvents(
  body: ReadableStream<Uint8Array>
): AsyncGenerator<ApiEvent, void> {
  for await (const { data } of readFrames(body)) yield JSON.parse(data) as ApiEvent
}

/** A server-sent event, as it was sent. */
interface Frame {
  /** Its name, if it has one. */
  event: string
  data: string
}

/** Reads any stream of server-sent events of the API. Each has its data on one line. */
export async function* readFrames(body: ReadableStream<Uint8Array>): AsyncGenerator<Frame, void> {
  const reader = body.getReader()
  const decoder = new TextDecoder()
  let text = ''
  try {
    for (;;) {
      const { done, value } = await reader.read()
      if (done) return
      text += decoder.decode(value, { stream: true })
      const frames = text.split('\n\n')
      text = frames.pop()! // Not complete yet.
      for (const frame of frames) {
        const lines = frame.split('\n')
        const valueOf = (field: string) =>
          lines.find((line) => line.startsWith(field))?.slice(field.length)
        const data = valueOf('data:')
        // The others are comments, which only keep the connection open.
        if (data) yield { event: valueOf('event:')?.trim() ?? '', data }
      }
    }
  } finally {
    await reader.cancel().catch(() => {}) // It may have failed already.
  }
}
