import type { Schemas } from './events'

export interface Answer<T> {
  data?: T
  /** Why it failed, for people. */
  problem?: string
  /** The end of the problem's type, such as `session-name-taken`. */
  kind?: string
  errors?: Schemas['ErrorDetail'][] | null
}

/** Waits for a call of the API client. It never throws: a failure is a problem in words. */
export async function answerOf<T>(
  call: Promise<{ data?: T; error?: Schemas['ErrorModel']; response: Response }>
): Promise<Answer<T>> {
  try {
    const { data, error, response } = await call
    if (response.ok) return { data }
    return {
      problem: sentence(error?.detail || `The local API answered with status ${response.status}`),
      kind: error?.type?.split('#')[1],
      errors: error?.errors
    }
  } catch {
    // fetch explains nothing that would help a person.
    return { problem: 'The local API could not be reached.' }
  }
}

export function sentence(text: string): string {
  const start = text.charAt(0).toUpperCase() + text.slice(1)
  return /[.!?]$/.test(start) ? start : `${start}.`
}
