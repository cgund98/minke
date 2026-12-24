// For unit tests: answers fetch as the API would, and sends events.
import type { ApiEvent, Schemas } from './events'

export class FakeApi {
  projects: Schemas['Project'][] = []
  sessions: Schemas['Session'][] = []
  overview: Schemas['Overview'] = { listId: 'o', revision: 1, rows: [] }
  models: Schemas['ChatModel'][] = []
  chat: Schemas['ChatPage'] = { listId: 'c', revision: 1, rows: [] }
  /** Each request, as `GET /api/v1/projects`. */
  readonly requests: string[] = []
  /** Runs before a request is answered. */
  before: (request: string) => void | Promise<void> = () => {}
  /** Answers in place of what is below, for a request that it knows. */
  answer: (request: Request) => Response | undefined = () => undefined
  #stream?: ReadableStreamDefaultController<Uint8Array>

  readonly fetch = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const request = new Request(input, init)
    const { pathname } = new URL(request.url, 'http://localhost')
    const path = pathname.replace('/api/v1', '')
    const name = `${request.method} ${path}`
    this.requests.push(name)
    await this.before(name)
    const answer = this.answer(request)
    if (answer) return answer
    if (path === '/health') return Response.json({ status: 'ok', version: '1.2.3' })
    if (path === '/projects') return Response.json({ projects: this.projects })
    if (path === '/models') return Response.json({ models: this.models })
    if (path === '/overview') return Response.json(this.overview)
    if (path === '/sessions') return Response.json({ sessions: this.sessions })
    if (path.endsWith('/chat')) return Response.json(this.chat)
    if (path === '/events/stream')
      return new Response(new ReadableStream({ start: (stream) => void (this.#stream = stream) }), {
        headers: { 'Content-Type': 'text/event-stream' }
      })
    return Response.json({ detail: `the fake API has no ${name}`, status: 404 }, { status: 404 })
  }

  send(type: ApiEvent['type'], data: unknown, subject?: string): void {
    this.write(
      `: a comment\n\nid: 1\nevent: ${type}\ndata: ${JSON.stringify({ type, data, subject })}\n\n`
    )
  }

  write(text: string): void {
    this.#stream?.enqueue(new TextEncoder().encode(text))
  }

  /** Ends the stream, as a lost connection does. */
  disconnect(): void {
    this.#stream?.close()
  }

  count(request: string): number {
    return this.requests.filter((name) => name === request).length
  }
}
