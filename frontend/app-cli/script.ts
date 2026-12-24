import { expect, type Page } from '@playwright/test'
import { pathToFileURL } from 'node:url'
import type { Shell } from '../e2e/shell.ts'
import { createApiClient, type ApiClient } from '../src/api/client.ts'
import type { AppCopy } from './app-copy.ts'
import { UsageError } from './arguments.ts'
import { sentence } from './background.ts'
import { outputFile, type CopyHandler } from './page-commands.ts'
import { newRepository } from './shell-commands.ts'

const LONGEST = 5 * 60_000

/** What a script gets. Its default export is a function that takes it. */
export interface App {
  page: Page
  expect: typeof expect
  /** The typed client of the API. */
  api: ApiClient
  /** Stands in for the Tauri shell. Not there with a copy of "make up". */
  shell: Shell
  /** Shows a title, if the script is recorded. */
  chapter(title: string, description?: string): Promise<void>
  /** Makes a Git repository, and returns its folder. */
  repository(name?: string): Promise<string>
}

export const scriptCommands: Record<string, CopyHandler> = {
  async run(copy, { arguments: [file], options }, { say, note }) {
    const page = await copy.page()
    // The query makes Node read the file again.
    const module = (await import(`${pathToFileURL(file!).href}?${Date.now()}`)) as {
      default?: (app: App) => unknown
    }
    if (typeof module.default !== 'function')
      throw new Error(`${file} has no function as its default export.`)
    const app: App = {
      page,
      expect,
      api: createApiClient(await copy.address()),
      get shell() {
        return copy.shell
      },
      chapter: (title, description) => copy.recording.chapter(title, description),
      repository: (name) => newRepository(copy, name)
    }

    if (typeof options.record === 'string') await copy.recording.start(page, options.record)
    const limit = new TimeLimit(LONGEST)
    try {
      const result = await Promise.race([module.default(app), limit.reached])
      if (result !== undefined) say(JSON.stringify(result, null, 2))
    } catch (error) {
      note(`screenshot: ${await pictureOfFailure(copy, page)}`)
      throw new Error(`${sentence(error)}${placeIn(file!, error)}`, { cause: error })
    } finally {
      limit.clear()
      if (options.record) say(await copy.recording.stop())
      // This ends everything that the script still waits for. The next command opens a new page.
      if (limit.isReached) await page.close()
    }
  },

  async record(copy, { arguments: [what, file] }, { say }) {
    if (what === 'start') {
      const path = file ?? outputFile('recordings', 'webm')
      await copy.recording.start(await copy.page(), path)
      say(`recording to ${path}`)
    } else if (what === 'stop' && !file) say(await copy.recording.stop())
    else throw new UsageError('Usage: app record start [file] | record stop')
  },

  async chapter(copy, { arguments: [title], options }) {
    if (!copy.recording.file) throw new Error('Nothing is being recorded.')
    await copy.recording.chapter(title!, options.text as string | undefined)
  }
}

class TimeLimit {
  isReached = false
  readonly reached: Promise<never>
  #timer?: NodeJS.Timeout

  constructor(time: number) {
    this.reached = new Promise((_, reject) => {
      this.#timer = setTimeout(() => {
        this.isReached = true
        reject(new Error(`The script took more than ${time / 60_000} minutes.`))
      }, time)
    })
  }

  clear(): void {
    clearTimeout(this.#timer)
  }
}

async function pictureOfFailure(copy: AppCopy, page: Page): Promise<string> {
  const path = outputFile('screenshots', 'png')
  try {
    await copy.recording.withoutOverlays(() => page.screenshot({ path, timeout: 5000 }))
    return path
  } catch {
    return 'none, the page does not answer'
  }
}

/** Where in the script something was thrown. */
export function placeIn(file: string, error: unknown): string {
  const stack = error instanceof Error ? (error.stack ?? '') : ''
  const [, line] = stack.split(`${pathToFileURL(file).href}?`)[1]?.match(/^\d+:(\d+)/) ?? []
  return line ? `\nat ${file}:${line}` : ''
}
