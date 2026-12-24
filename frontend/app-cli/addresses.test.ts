// @vitest-environment node
import { expect, test } from 'vitest'
import { apiAddress, routes } from './api-commands'
import { ownAddress } from './page-commands'

const origin = 'http://127.0.0.1:1234'

test('the token goes only to routes of the API', () => {
  expect(apiAddress(origin, '/api/v1/chat?after=2')).toBe(`${origin}/api/v1/chat?after=2`)
  for (const path of [
    '/docs',
    '//evil.example/api/v1/x',
    'https://evil.example/api/v1/x',
    '/api/v1/../x'
  ])
    expect(() => apiAddress(origin, path), path).toThrow('has to begin with /api/v1/')
})

test('only pages of the copy can be opened', () => {
  expect(ownAddress(origin, '/#/settings')).toBe(`${origin}/#/settings`)
  for (const path of ['https://evil.example', '//evil.example', 'file:///etc/passwd'])
    expect(() => ownAddress(origin, path), path).toThrow('Only pages of')
})

test('lists the routes with a word', () => {
  expect(routes('HEALTH')).toBe('GET    /api/v1/health  get-health')
  expect(routes().split('\n').length).toBeGreaterThan(20)
})
