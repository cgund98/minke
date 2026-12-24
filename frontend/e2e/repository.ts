import { execFileSync } from 'node:child_process'
import { mkdir } from 'node:fs/promises'
import { join } from 'node:path'

/** Makes a Git repository in the folder, with one commit and a folder "src". */
export async function makeRepository(folder: string): Promise<void> {
  await mkdir(join(folder, 'src'), { recursive: true })
  const git = (...args: string[]) => execFileSync('git', ['-C', folder, ...args])
  git('init', '-q', '-b', 'main')
  // Minke commits in it too, not only this function.
  git('config', 'user.name', 'Test')
  git('config', 'user.email', 'test@example.com')
  git('config', 'commit.gpgsign', 'false')
  git('config', 'core.hooksPath', join(folder, '.git', 'hooks'))
  git('commit', '-q', '--allow-empty', '-m', 'first')
}
