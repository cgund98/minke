// The desktop shell. This folder is the only one that imports @tauri-apps/api.
import { invoke, isTauri } from '@tauri-apps/api/core'
import { listen } from '@tauri-apps/api/event'

export interface ApiAddress {
  /** Empty in a browser, where Vite proxies /api. */
  origin: string
  /** Null in a browser: the API runs with --dev and asks for none. */
  token: string | null
}

/** Waits until the sidecar is ready. Rejects with a sentence the user can read. */
export async function apiAddress(): Promise<ApiAddress> {
  if (!isTauri()) return { origin: '', token: null }
  return invoke<ApiAddress>('api_connection')
}

/** Starts the sidecar again after it failed. */
export async function restartApi(): Promise<void> {
  if (isTauri()) await invoke('restart_api')
}

/** Calls back with a sentence when the sidecar stops by itself. */
export async function onApiStopped(callback: (reason: string) => void): Promise<void> {
  if (isTauri()) await listen<string>('api-stopped', (event) => callback(event.payload))
}

/** Whether chooseFolder works. In a browser, the API may run on another computer. */
export function hasFolderPicker(): boolean {
  return isTauri()
}

/** Shows the system's folder picker. Returns nothing when the person cancels it. */
export async function chooseFolder(): Promise<string | undefined> {
  return (await invoke<string | null>('choose_folder')) ?? undefined
}

/** The apps that can open a worktree, by the names that the shell has for them. */
export type AppId = 'vscode' | 'vscode-insiders' | 'cursor' | 'zed' | 'finder'

/** Whether openIn, showInFinder, and openServer work. A browser cannot start apps. */
export function canOpenApps(): boolean {
  return isTauri()
}

/** Which of the apps are on this computer, in the order of a menu. */
export async function installedApps(): Promise<AppId[]> {
  return isTauri() ? invoke<AppId[]>('installed_apps') : []
}

/**
 * Opens a folder in an app, or a file of that folder. Rejects with a sentence, such as when the app
 * is missing.
 */
export async function openIn(app: AppId, folder: string, file?: string): Promise<void> {
  await invoke('open_in', { app, folder, file })
}

/** Shows a file in Finder, without opening it. Rejects with a sentence. */
export async function showInFinder(path: string): Promise<void> {
  await invoke('show_in_finder', { path })
}

/** Opens a port of this computer in the person's browser. */
export async function openServer(port: number): Promise<void> {
  await invoke('open_server', { port })
}

/** Shows a page in the person's browser. Anything but https is refused. */
export async function openInBrowser(url: string): Promise<void> {
  if (!url.startsWith('https://')) return
  if (isTauri()) await invoke('open_in_browser', { url })
  else window.open(url, '_blank', 'noopener')
}

/** Whether the system draws window buttons over the page. */
export function hasWindowButtons(): boolean {
  return isTauri()
}
