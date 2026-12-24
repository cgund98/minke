import { readFile, rename, writeFile } from 'node:fs/promises'
import { addOrigin, git } from './branches'
import type { Shell } from './shell'

/** A code review as GitHub's API returns it. */
interface Review {
  state: string
  title: string
  baseRefName: string
  updatedAt?: string
  [field: string]: unknown
}

/**
 * What the fake GitHub has, in the file that fake-gh.mjs reads. A test changes it as people on
 * GitHub would.
 */
export class GitHub {
  #changes = 0

  private constructor(
    private readonly file: string,
    readonly origin: string
  ) {}

  /** Gives the repository an origin with an address on GitHub. It is a folder all the same. */
  static async open(shell: Shell, repository: string): Promise<GitHub> {
    const origin = addOrigin(repository)
    const address = 'https://github.com/acme/app.git'
    git(repository, 'config', `url.${origin}.insteadOf`, address)
    git(repository, 'remote', 'set-url', 'origin', address)
    const hub = new GitHub(shell.gitHubFile, origin)
    await hub.#write({ origin })
    return hub
  }

  async review(): Promise<Review> {
    return (JSON.parse(await readFile(this.file, 'utf8')) as { review: Review }).review
  }

  /** Somebody does something with the code review. */
  async change(fields: Partial<Review>): Promise<void> {
    const review = { ...(await this.review()), ...fields, updatedAt: String(++this.#changes) }
    await this.#write({ origin: this.origin, review })
  }

  async signOut(): Promise<void> {
    await this.#write({ origin: this.origin, signedOut: true })
  }

  async #write(content: object): Promise<void> {
    // In one step, as gh may read it now.
    await writeFile(`${this.file}.new`, JSON.stringify(content))
    await rename(`${this.file}.new`, this.file)
  }
}

export const comment = (id: string, login: string, body: string) => ({
  path: 'retry.ts',
  line: 1,
  comments: {
    nodes: [
      {
        id,
        body,
        createdAt: new Date().toISOString(),
        authorAssociation: 'MEMBER',
        author: { login }
      }
    ]
  }
})

/** The checks of the newest commit. */
export const passed = (name: string) => ({
  nodes: [
    {
      commit: {
        statusCheckRollup: {
          contexts: {
            nodes: [
              {
                id: name,
                name,
                status: 'COMPLETED',
                conclusion: 'SUCCESS',
                completedAt: new Date().toISOString()
              }
            ]
          }
        }
      }
    }
  ]
})
