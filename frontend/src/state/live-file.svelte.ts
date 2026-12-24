import type { Schemas } from '../api/events'
import type { Answer } from '../api/request'

type WorktreeFile = Schemas['WorktreeFile']

/** How long to wait after an answer before the file is read again. */
export const POLL_MS = 2_000

/** A file of a worktree, as it was last read. */
export class LiveFile {
  view = $state.raw<WorktreeFile>()
  /** Why it could not be read the last time. */
  problem = $state('')
  /** Whether the file was gone the last time, although it is still shown. */
  #missed = false
  readonly #read: (unless?: string) => Promise<Answer<WorktreeFile>>

  /** `read` answers with nothing at all while the file still has the version `unless`. */
  constructor(read: (unless?: string) => Promise<Answer<WorktreeFile>>) {
    this.#read = read
  }

  /** Reads the file now, and again and again while the page can be seen. Returns what ends it. */
  follow(): () => void {
    let timer: ReturnType<typeof setTimeout> | undefined
    let isReading = false
    let isOver = false
    const look = async () => {
      clearTimeout(timer)
      if (isOver || isReading || document.hidden) return
      isReading = true
      const answer = await this.#read(this.view?.version)
      isReading = false
      if (isOver) return
      this.#take(answer)
      timer = setTimeout(look, POLL_MS)
    }
    const onvisible = () => void look()
    document.addEventListener('visibilitychange', onvisible)
    void look()
    return () => {
      isOver = true
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', onvisible)
    }
  }

  #take({ data, problem = '' }: Answer<WorktreeFile>): void {
    this.problem = problem
    if (problem) return
    // Some programs save by deleting the file and writing it again.
    const isGone = data?.kind === 'missing' && !!this.view
    if (isGone && !this.#missed) {
      this.#missed = true
      return
    }
    this.#missed = false
    if (data) this.view = data
  }
}
