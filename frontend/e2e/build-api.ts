import { execFileSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'

export const API_BINARY = fileURLToPath(
  new URL('../node_modules/.cache/minke/minke-api', import.meta.url)
)

/**
 * Builds the API once per run, so the tests never use an old one. The tag gives it the fake agent of
 * backend/internal/adapters/fakeagent/, and leaves the real one out.
 */
export default function buildApi(): void {
  execFileSync(
    'go',
    [
      ...['build', '-tags', 'fakeagent', '-ldflags', '-X main.version=e2e'],
      ...['-o', API_BINARY, './cmd/minke-api']
    ],
    { cwd: fileURLToPath(new URL('../../backend', import.meta.url)), stdio: 'inherit' }
  )
}
