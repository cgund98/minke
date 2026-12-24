/** What the Environment window says about a sandbox, real or sample. */
export interface EnvironmentAbout {
  lamp: 'on' | 'off' | 'working' | 'needs'
  title: string
  text: string
  /** The name of the button that brings it up. */
  fix?: string
}

export interface SetupStep {
  name: string
  state: 'done' | 'now' | 'failed' | 'next'
}

export type Act = 'Stop' | 'Restart' | 'Rebuild'

export const APPS = ['VS Code', 'Zed', 'Finder'] as const
export type App = (typeof APPS)[number]
