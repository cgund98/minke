/** What the background process answers a request with: any number of outputs, then the exit code. */
export type Answer = { to: 'stdout' | 'stderr'; base64: string } | { exit: number }

/** Reads the JSON lines of a socket, which arrive in pieces of any size. */
export async function* readLines(socket: AsyncIterable<Buffer>): AsyncGenerator<unknown, void> {
  const decoder = new TextDecoder()
  let text = ''
  for await (const bytes of socket) {
    text += decoder.decode(bytes, { stream: true })
    const lines = text.split('\n')
    text = lines.pop()!
    for (const line of lines) yield JSON.parse(line)
  }
}

export const line = (message: unknown): string => `${JSON.stringify(message)}\n`
