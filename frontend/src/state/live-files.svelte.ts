import { SvelteMap } from 'svelte/reactivity'
import type { Schemas } from '../api/events'
import type { Answer } from '../api/request'

type FolderContent = Schemas['FolderContent']

/** The folders of a worktree that were read. The top one has an empty path. */
export class LiveFiles {
  readonly folders = new SvelteMap<string, FolderContent>()
  /** Why a folder could not be read the last time. */
  readonly problems = new SvelteMap<string, string>()
  // eslint-disable-next-line svelte/prefer-svelte-reactivity -- nothing on screen reads it
  readonly #reads = new Map<string, number>()
  readonly #read: (folder: string) => Promise<Answer<FolderContent>>

  constructor(read: (folder: string) => Promise<Answer<FolderContent>>) {
    this.#read = read
  }

  /** Reads a folder. What was known of it stays until then. */
  async load(folder: string): Promise<void> {
    const read = (this.#reads.get(folder) ?? 0) + 1
    this.#reads.set(folder, read)
    const { data, problem } = await this.#read(folder)
    if (read !== this.#reads.get(folder)) return // Another one has begun since.
    if (problem) this.problems.set(folder, problem)
    else this.problems.delete(folder)
    if (data) this.folders.set(folder, data)
  }
}
