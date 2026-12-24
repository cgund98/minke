import { installedApps as readInstalledApps, type AppId } from '../infra/shell'

export type { AppId }

export const APP_NAMES: Record<AppId, string> = {
  vscode: 'VS Code',
  'vscode-insiders': 'VS Code Insiders',
  cursor: 'Cursor',
  zed: 'Zed',
  finder: 'Finder'
}

const KEY = 'minke.hidden-apps'

/** The apps of this computer that can open a worktree. In a browser there are none. */
export class InstalledApps {
  ids = $state.raw<AppId[]>([])
  /**
   * Those that the person has turned off, so that one that is installed later is on. Kept in the
   * browser's storage until settings have an API.
   */
  #hidden = $state.raw<readonly string[]>(localStorage.getItem(KEY)?.split(',') ?? [])
  /** Those that the menus offer. */
  readonly shown = $derived(this.ids.filter((id) => this.isShown(id)))

  isShown(id: AppId): boolean {
    return !this.#hidden.includes(id)
  }

  show(id: AppId, on: boolean): void {
    const others = this.#hidden.filter((each) => each !== id)
    this.#hidden = on ? others : [...others, id]
    if (this.#hidden.length) localStorage.setItem(KEY, this.#hidden.join(','))
    else localStorage.removeItem(KEY)
  }

  /** Looks again, because the person may have installed one. */
  async refresh(): Promise<void> {
    this.ids = await readInstalledApps()
  }
}

/** One for the window. */
export const installedApps = new InstalledApps()
