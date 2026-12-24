import type { Locator } from '@playwright/test'
import { mkdir } from 'node:fs/promises'
import { dirname, join } from 'node:path'
import type { AppCopy } from './app-copy.ts'
import { numberOf } from './arguments.ts'
import type { Output } from './background.ts'
import type { Request } from './arguments.ts'
import { STATE } from './places.ts'
import { readRefs } from './refs.ts'

export type CopyHandler = (copy: AppCopy, request: Request, output: Output) => Promise<void>

/** How long to wait for an element to become usable. */
const USABLE = { timeout: 5000 }

export const pageCommands: Record<string, CopyHandler> = {
  async open(copy, { arguments: [path] }, { say }) {
    const page = await copy.page()
    if (path !== undefined) await page.goto(ownAddress(copy.origin, path))
    say(`${page.url()}\n${await page.title()}`)
  },

  async snapshot(copy, _, { say }) {
    const page = await copy.page()
    const snapshot = await page.ariaSnapshot({ mode: 'ai' })
    copy.refs = readRefs(snapshot)
    say(snapshot)
  },

  async click(copy, { arguments: [ref], options }, { say }) {
    const { element, name } = await find(copy, ref!)
    const button = options.right ? 'right' : 'left'
    await element.click({ button, clickCount: options.double ? 2 : 1, ...USABLE })
    say(`clicked ${name}`)
  },

  async fill(copy, { arguments: [ref, text], options }, { say }) {
    const { element, name } = await find(copy, ref!)
    await element.fill(text!, USABLE)
    if (options.submit) await element.press('Enter', USABLE)
    say(`filled ${name}`)
  },

  async type(copy, { arguments: [text] }) {
    await (await copy.page()).keyboard.type(text!)
  },

  async press(copy, { arguments: [key] }) {
    await (await copy.page()).keyboard.press(key!)
  },

  async hover(copy, { arguments: [ref] }, { say }) {
    const { element, name } = await find(copy, ref!)
    await element.hover(USABLE)
    say(`the pointer is on ${name}`)
  },

  async wait(copy, request) {
    const [text] = request.arguments
    const seconds = numberOf(request, 'timeout', 10)
    const { gone } = request.options
    const page = await copy.page()
    try {
      await page
        .getByText(text!)
        .or(page.getByLabel(text!)) // Names, which a snapshot shows like text.
        .filter({ visible: true })
        .first()
        .waitFor({ state: gone ? 'hidden' : 'visible', timeout: seconds * 1000 })
    } catch (error) {
      if ((error as Error).name !== 'TimeoutError') throw error
      throw new Error(`"${text}" is ${gone ? 'still' : 'not'} visible after ${seconds} seconds.`, {
        cause: error
      })
    }
  },

  async screenshot(copy, { arguments: [file], options }, { say }) {
    const page = await copy.page()
    const path = file ?? outputFile('screenshots', 'png')
    await mkdir(dirname(path), { recursive: true })
    const what = typeof options.ref === 'string' ? (await find(copy, options.ref)).element : page
    await copy.recording.withoutOverlays(() => what.screenshot({ path }))
    say(path)
  }
}

/** A new file for the output of a command that names none. */
export function outputFile(folder: 'screenshots' | 'recordings', ending: string): string {
  return join(STATE, folder, `${new Date().toISOString().replaceAll(/[:.]/g, '-')}.${ending}`)
}

/**
 * The address of a page of the copy. Another site would get the functions that stand in for Tauri,
 * and one of them returns the token.
 */
export function ownAddress(origin: string, path: string): string {
  const address = new URL(path, origin)
  if (address.origin !== origin) throw new Error(`Only pages of ${origin} can be opened.`)
  return address.href
}

/** Finds the element of a ref. It has to be the one that the last snapshot showed. */
async function find(copy: AppCopy, ref: string): Promise<{ element: Locator; name: string }> {
  const page = await copy.page()
  const name = copy.refs.get(ref)
  if (!name) throw new Error(`${ref} is not in the last snapshot. Run "app snapshot" again.`)
  // The name is what a recording says. Without it, that would be the selector.
  const element = page.locator(`aria-ref=${ref}`).describe(name)
  // An element behind a dialog has no ref while that is open. Playwright says so with an error or a 0.
  if ((await element.count().catch(() => 0)) === 0)
    throw new Error(`${name} (${ref}) is not on the page any more. Run "app snapshot" again.`)
  return { element, name }
}
