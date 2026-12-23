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

/** Whether the system draws window buttons over the page. */
export function hasWindowButtons(): boolean {
  return isTauri()
}
