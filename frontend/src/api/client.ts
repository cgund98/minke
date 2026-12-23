import createClient from 'openapi-fetch'
import type { ApiAddress } from '../infra/shell'
import type { paths } from './schema'

export type ApiClient = ReturnType<typeof createApiClient>

export function createApiClient({ origin, token }: ApiAddress) {
  return createClient<paths>({
    baseUrl: origin,
    headers: token ? { Authorization: `Bearer ${token}` } : {}
  })
}
