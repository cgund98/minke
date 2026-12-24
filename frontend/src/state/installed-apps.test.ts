import { beforeEach, expect, test } from 'vitest'
import { InstalledApps } from './installed-apps.svelte'

beforeEach(() => localStorage.clear())

test('offers every app until one is turned off, and remembers that', () => {
  const apps = new InstalledApps()
  apps.ids = ['vscode', 'zed', 'finder']
  expect(apps.shown).toEqual(['vscode', 'zed', 'finder'])
  apps.show('zed', false)
  apps.show('finder', false)
  expect(apps.shown).toEqual(['vscode'])

  const later = new InstalledApps()
  // Cursor was installed meanwhile.
  later.ids = ['vscode', 'cursor', 'zed', 'finder']
  expect(later.shown).toEqual(['vscode', 'cursor'])
  later.show('zed', true)
  later.show('finder', true)
  expect(later.shown).toEqual(later.ids)
  expect(new InstalledApps().isShown('zed')).toBe(true)
})
