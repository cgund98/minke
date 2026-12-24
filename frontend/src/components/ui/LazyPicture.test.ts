import { render, screen } from '@testing-library/svelte'
import { tick } from 'svelte'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import LazyPicture from './LazyPicture.svelte'
import { RETRY_MS } from './picture-loading'

let inSight: boolean
let options: IntersectionObserverInit | undefined

beforeEach(() => {
  inSight = true
  vi.stubGlobal(
    'IntersectionObserver',
    class {
      private isOn = true
      constructor(
        private readonly seen: (entries: { isIntersecting: boolean }[]) => void,
        given?: IntersectionObserverInit
      ) {
        options = given
      }
      observe() {
        queueMicrotask(() => this.isOn && this.seen([{ isIntersecting: inSight }]))
      }
      disconnect() {
        this.isOn = false
      }
    }
  )
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

async function settle() {
  await new Promise((done) => setTimeout(done))
  await tick()
}

const picture = () => new Blob(['x'], { type: 'image/png' })

test('is fetched only when it is in sight, and not again with every new message', async () => {
  const load = vi.fn(async () => picture())
  inSight = false
  const { unmount } = render(LazyPicture, { id: '1', name: 'a.png', load })
  await settle()
  expect(load).not.toHaveBeenCalled()
  unmount()

  inSight = true
  const { rerender } = render(LazyPicture, { id: '1', name: 'a.png', load })
  await settle()
  expect(screen.getByRole('img', { name: 'a.png' })).toBeTruthy()
  await rerender({ id: '1', name: 'a.png', load, waits: true })
  await settle()
  expect(load).toHaveBeenCalledTimes(1)
})

test('a missing one is fetched again when Claude has finished', async () => {
  const load = vi.fn<() => Promise<Blob | string>>(async () => 'No longer there')
  const props = { id: 'a.png', name: 'a.png', load }
  const { rerender } = render(LazyPicture, { ...props, waits: true })
  await settle()
  expect(load).toHaveBeenCalledTimes(1)
  expect(screen.queryByText(/No longer there/)).toBeNull()

  load.mockResolvedValue(picture())
  await rerender({ ...props, waits: false })
  await settle()
  expect(screen.getByRole('img', { name: 'a.png' })).toBeTruthy()
})

test('says so when there is none', async () => {
  render(LazyPicture, { id: '1', name: 'a.png', load: async () => 'No longer there' })
  await settle()
  expect(screen.getByText(/No longer there/).textContent).toContain('a.png')
})

test('is tried again after a failure, until there is an answer', async () => {
  vi.useFakeTimers()
  const load = vi.fn<() => Promise<Blob | string | undefined>>(async () => undefined)
  const { unmount } = render(LazyPicture, { id: '1', name: 'a.png', load })
  await vi.advanceTimersByTimeAsync(0)
  expect(screen.getByText(/Could not be loaded/)).toBeTruthy()
  load.mockResolvedValue(picture())
  await vi.advanceTimersByTimeAsync(RETRY_MS)
  expect(screen.getByRole('img', { name: 'a.png' })).toBeTruthy()
  await vi.advanceTimersByTimeAsync(10 * RETRY_MS)
  expect(load).toHaveBeenCalledTimes(2)

  load.mockResolvedValue(undefined)
  unmount()
  const other = render(LazyPicture, { id: '1', name: 'a.png', load })
  await vi.advanceTimersByTimeAsync(0)
  expect(load).toHaveBeenCalledTimes(3)
  other.unmount()
  await vi.advanceTimersByTimeAsync(10 * RETRY_MS)
  expect(load).toHaveBeenCalledTimes(3) // Nobody looks at it any more.
})

test('is fetched again when Claude is done, and drawn again only if it is another', async () => {
  const makeUrl = vi.spyOn(URL, 'createObjectURL')
  const load = vi.fn(async () => picture())
  const props = { id: 'a.png', name: 'a.png', load }
  const { rerender } = render(LazyPicture, props)
  await settle()
  const afterTurn = async () => {
    await rerender({ ...props, changing: true })
    await settle()
    await rerender({ ...props, changing: false })
    await settle()
    await settle()
  }
  await afterTurn()
  expect(load).toHaveBeenCalledTimes(2)
  expect(makeUrl).toHaveBeenCalledTimes(1)

  load.mockResolvedValue(new Blob(['y'], { type: 'image/png' }))
  await afterTurn()
  expect(load).toHaveBeenCalledTimes(3)
  expect(makeUrl).toHaveBeenCalledTimes(2)
})

test('counts as nearly in sight by what it scrolls in', async () => {
  const main = document.createElement('main')
  main.style.overflowY = 'auto'
  const inside = main.appendChild(document.createElement('div'))
  document.body.append(main)
  render(LazyPicture, { target: inside, props: { id: '1', name: 'a', load: async () => 'x' } })
  await settle()
  expect(options).toEqual({ root: main, rootMargin: '600px' })
  main.remove()
})
