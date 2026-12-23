import { createApiClient, type ApiClient } from '../api/client'
import { apiAddress, onApiStopped, restartApi } from '../infra/shell'

export type ConnectionStatus =
  | { kind: 'starting' }
  | { kind: 'ready'; client: ApiClient; version: string }
  | { kind: 'failed'; reason: string }

/** The link to the local API. Nothing else in the UI can work until it is ready. */
export class Connection {
  status = $state.raw<ConnectionStatus>({ kind: 'starting' })

  /** Connects, and follows the API from then on. Call it once. */
  async open(): Promise<void> {
    await this.#connect(() =>
      onApiStopped((reason) => {
        this.status = { kind: 'failed', reason }
      })
    )
  }

  async retry(): Promise<void> {
    this.status = { kind: 'starting' }
    await this.#connect(restartApi)
  }

  async #connect(before?: () => Promise<void>): Promise<void> {
    try {
      await before?.()
      const client = createApiClient(await apiAddress())
      const { data, response } = await client.GET('/api/v1/health')
      if (!data) throw new Error(`The local API answered with status ${response.status}.`)
      this.status = { kind: 'ready', client, version: data.version }
    } catch (error) {
      this.status = { kind: 'failed', reason: reasonFor(error) }
    }
  }
}

function reasonFor(error: unknown): string {
  // Tauri rejects with the command's error itself, which is a string.
  if (typeof error === 'string') return error
  // fetch throws a TypeError whose text differs per browser and explains nothing.
  if (error instanceof TypeError) return 'The local API could not be reached.'
  return error instanceof Error ? error.message : String(error)
}
