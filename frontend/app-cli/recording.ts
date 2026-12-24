import type { Page } from '@playwright/test'
import { mkdir } from 'node:fs/promises'
import { dirname } from 'node:path'

/** Records the page to a WebM file, one recording at a time. */
export class Recording {
  #current?: { page: Page; file: string; since: number }

  get file(): string | undefined {
    return this.#current?.file
  }

  async start(page: Page, file: string): Promise<void> {
    if (this.#current) throw new Error(`Already recording to ${this.#current.file}.`)
    if (!file.endsWith('.webm')) throw new Error(`A recording has to end in .webm: ${file}`)
    await mkdir(dirname(file), { recursive: true })
    await page.screencast.start({ path: file, size: page.viewportSize() ?? undefined })
    this.#current = { page, file, since: Date.now() }
    // A pointer that moves to each target, and what is done in a corner.
    await page.screencast.showActions()
  }

  /** Returns the file and its length, in words. */
  async stop(): Promise<string> {
    const current = this.#current
    if (!current) throw new Error('Nothing is being recorded.')
    this.#current = undefined
    const seconds = (Date.now() - current.since) / 1000
    await current.page.screencast.hideActions()
    await current.page.screencast.stop()
    return `${current.file} (${seconds.toFixed(1)} s)`
  }

  /** Shows a title over the page. Without a recording there is nobody to read it. */
  async chapter(title: string, description?: string): Promise<void> {
    await this.#current?.page.screencast.showChapter(title, { description })
  }

  /** Takes a picture without the pointer and titles of the recording. */
  async withoutOverlays<T>(picture: () => Promise<T>): Promise<T> {
    const screencast = this.#current?.page.screencast
    await screencast?.hideOverlays()
    try {
      return await picture()
    } finally {
      await screencast?.showOverlays()
    }
  }
}
