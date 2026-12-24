import { installedApps as readInstalledApps, type AppId } from '../infra/shell'

export type { AppId }

export const APP_NAMES: Record<AppId, string> = {
  vscode: 'VS Code',
  'vscode-insiders': 'VS Code Insiders',
  cursor: 'Cursor',
  zed: 'Zed',
  finder: 'Finder'
}

/** The apps of this computer that can open a worktree. In a browser there are none. */
class InstalledApps {
  ids = $state.raw<AppId[]>([])

  /** Looks again, because the person may have installed one. */
  async refresh(): Promise<void> {
    this.ids = await readInstalledApps()
  }
}

/** One for the window. */
export const installedApps = new InstalledApps()
