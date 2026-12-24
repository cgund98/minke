import { execFile } from 'node:child_process'
import { fileURLToPath } from 'node:url'
import { promisify } from 'node:util'

export const API_BINARY = fileURLToPath(
  new URL('../node_modules/.cache/minke/minke-api', import.meta.url)
)

/** Builds the API once per run, so the tests never use an old one. */
export default async function setUp(): Promise<void> {
  await buildApi(API_BINARY)
}

/**
 * The tag gives it the fake agent of backend/internal/adapters/fakeagent/, and leaves the real one
 * out. Rejects with what the compiler said.
 */
export async function buildApi(output: string): Promise<void> {
  await promisify(execFile)(
    'go',
    [
      ...['build', '-tags', 'fakeagent', '-ldflags', '-X main.version=e2e'],
      ...['-o', output, './cmd/minke-api']
    ],
    { cwd: fileURLToPath(new URL('../../backend', import.meta.url)) }
  )
}
