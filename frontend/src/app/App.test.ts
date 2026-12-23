import { render, screen } from '@testing-library/svelte'
import { beforeEach, expect, test, vi } from 'vitest'
import { FakeApi } from '../api/fake-api'
import * as shell from '../infra/shell'
import App from './App.svelte'

vi.mock('../infra/shell')

const fetchMock = vi.fn<typeof fetch>()
let api: FakeApi

beforeEach(() => {
  vi.resetAllMocks()
  window.location.hash = ''
  vi.stubGlobal('fetch', fetchMock)
  vi.mocked(shell.apiAddress).mockResolvedValue({
    origin: 'http://127.0.0.1:5000',
    token: 'secret'
  })
  api = new FakeApi()
  fetchMock.mockImplementation(api.fetch)
})

test('connects with the token and shows the version in settings', async () => {
  render(App)
  ;(await screen.findByRole('button', { name: 'Settings' })).click()

  expect(await screen.findByText(/version 1\.2\.3/)).toBeTruthy()
  const request = fetchMock.mock.calls[0]![0] as Request
  expect(request.url).toBe('http://127.0.0.1:5000/api/v1/health')
  expect(request.headers.get('Authorization')).toBe('Bearer secret')
})

test('says why the API did not start, and tries again', async () => {
  vi.mocked(shell.apiAddress).mockRejectedValueOnce('The local API stopped: no space left')
  render(App)

  expect(await screen.findByText(/no space left/)).toBeTruthy()
  screen.getByRole('button', { name: 'Try again' }).click()

  expect(await screen.findByRole('navigation', { name: 'Sessions' })).toBeTruthy()
  expect(shell.restartApi).toHaveBeenCalledOnce()
})

test('notices when the API stops later', async () => {
  let stop: (reason: string) => void = () => {}
  vi.mocked(shell.onApiStopped).mockImplementation(async (callback) => {
    stop = callback
  })
  render(App)
  await screen.findByRole('navigation', { name: 'Sessions' })

  stop('The local API stopped.')

  expect(await screen.findByText('The local API stopped.')).toBeTruthy()
})

test('says why the sessions cannot be loaded, and shows them once they can', async () => {
  api.before = (request) => {
    if (request === 'GET /projects') throw new TypeError('Load failed')
  }
  render(App)
  expect(await screen.findByText('The local API could not be reached.')).toBeTruthy()

  api.before = () => {}

  expect(
    await screen.findByRole('navigation', { name: 'Sessions' }, { timeout: 3_000 })
  ).toBeTruthy()
})
