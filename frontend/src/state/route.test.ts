import { beforeEach, expect, test } from 'vitest'
import { Route } from './route.svelte'

beforeEach(() => void (window.location.hash = ''))

test('keeps the page in the address', () => {
  new Route().openSession('my project/50%')
  expect(new Route().page).toEqual({ kind: 'session', id: 'my project/50%' })

  new Route().openNew('harbor-api')
  expect(new Route().page).toEqual({ kind: 'new', project: 'harbor-api' })
})

test('settings open over a page, and closing them goes back to it', () => {
  const route = new Route()
  route.openSession('a/b')
  route.openSettings()
  expect(route.settings).toBe(true)
  expect(route.page).toEqual({ kind: 'session', id: 'a/b' })

  route.closeSettings()
  expect(route.settings).toBe(false)
  expect(window.location.hash).toBe('#/sessions/a/b')
})

test('survives an address typed by hand', () => {
  window.location.hash = '#/sessions/100%/x'
  expect(new Route().page).toEqual({ kind: 'session', id: '100%/x' })
})
