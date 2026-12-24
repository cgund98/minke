import type { Page } from '@playwright/test'

const QUIET = 250
const LONGEST = 2000
const MOST = 50

/** What went wrong in the page and the API since the last command. */
export class Problems {
  #lines: string[] = []
  #more = 0
  #quietAt = 0

  add(line: string): void {
    this.#quietAt = Date.now() + QUIET
    if (this.#lines.length < MOST) this.#lines.push(line)
    else this.#more++
  }

  /** Waits until nothing new comes: a request can fail after the click that caused it. */
  async settle(): Promise<void> {
    const end = Date.now() + LONGEST
    this.#quietAt = Date.now() + QUIET
    for (;;) {
      const left = Math.min(end, this.#quietAt) - Date.now()
      if (left <= 0) return
      await new Promise((resolve) => setTimeout(resolve, left))
    }
  }

  /** Returns them, and forgets them. */
  take(): string[] {
    const lines = this.#lines
    if (this.#more) lines.push(`… and ${this.#more} more`)
    this.#lines = []
    this.#more = 0
    return lines
  }

  watchPage(page: Page): void {
    page.on('pageerror', (error) => this.add(`page error: ${error.message}`))
    page.on('crash', () => this.add('the page crashed'))
    page.on('console', (message) => {
      if (message.type() === 'error') this.add(`console error: ${message.text()}`)
    })
    page.on('response', (response) => {
      const { pathname } = new URL(response.url())
      if (response.status() >= 500 && pathname.startsWith('/api/'))
        this.add(`${response.status()} ${response.request().method()} ${pathname}`)
    })
  }

  watchLogLine(line: string): void {
    if (/^time=\S+ level=ERROR /.test(line)) this.add(`api log: ${line}`)
  }
}
