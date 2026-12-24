/** A picture, or why there is none, or nothing when it could not be loaded now. */
export type PictureAnswer = Blob | string | undefined

export const NOT_LOADED = 'Could not be loaded'

/** How long to wait after a failure, such as a lost connection. */
export const RETRY_MS = 3_000

/** Loads something, again and again until `take` accepts the answer. Returns what ends it. */
export function keepTrying<T>(load: () => Promise<T>, take: (answer: T) => boolean): () => void {
  let timer: ReturnType<typeof setTimeout> | undefined
  let isOver = false
  const look = async () => {
    const answer = await load()
    if (!isOver && !take(answer)) timer = setTimeout(look, RETRY_MS)
  }
  void look()
  return () => {
    isOver = true
    clearTimeout(timer)
  }
}

/** Returns `known` if it is the same picture, so that it is not drawn again. */
export async function sameOr(known: unknown, answer: PictureAnswer): Promise<PictureAnswer> {
  if (!(known instanceof Blob && answer instanceof Blob) || known.size !== answer.size)
    return answer
  const [a, b] = await Promise.all([known.arrayBuffer(), answer.arrayBuffer()])
  const bytes = new Uint8Array(b)
  return new Uint8Array(a).every((byte, index) => byte === bytes[index]) ? known : answer
}

/** What an element scrolls in. Without any, that is the window. */
export function scrollerOf(element: HTMLElement): HTMLElement | null {
  let parent = element.parentElement
  while (parent && !/auto|scroll/.test(getComputedStyle(parent).overflowY))
    parent = parent.parentElement
  return parent
}
