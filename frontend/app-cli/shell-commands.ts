import { existsSync } from 'node:fs'
import { join } from 'node:path'
import { makeRepository } from '../e2e/repository.ts'
import type { AppCopy } from './app-copy.ts'
import type { CopyHandler } from './page-commands.ts'

export const shellCommands: Record<string, CopyHandler> = {
  async repository(copy, { arguments: [name] }, { say }) {
    say(await newRepository(copy, name))
  },

  async 'choose-folder'(copy, { arguments: [path] }) {
    copy.shell.foldersToChoose.push(path!)
  },

  async 'shell-calls'(copy, _, { say }) {
    const { opened, openedPages, hasQuit } = copy.shell
    say(JSON.stringify({ opened, openedPages, hasQuit }, null, 2))
  },

  async 'crash-api'(copy) {
    const { shell } = copy
    await shell.connection() // Without a running API there is nothing to crash.
    await shell.crashApi()
  },

  async 'request-quit'(copy) {
    await copy.shell.requestQuit()
  }
}

/** Makes a repository among the copy's data, and returns its folder. */
export async function newRepository(copy: AppCopy, name = 'app'): Promise<string> {
  if (!/^\w[\w.-]*$/.test(name)) throw new Error(`"${name}" cannot be the name of a repository.`)
  const folder = join(copy.repositories, name)
  if (existsSync(folder)) throw new Error(`${folder} exists already.`)
  await makeRepository(folder)
  return folder
}
