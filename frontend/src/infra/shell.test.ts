import { afterEach, expect, test, vi } from 'vitest'
import { openInBrowser } from './shell'

afterEach(() => vi.restoreAllMocks())

test('opens web pages only', async () => {
  const open = vi.spyOn(window, 'open').mockReturnValue(null)
  for (const url of ['https://example.com/', 'http://localhost:5173/', 'HTTP://example.com/'])
    await openInBrowser(url)
  expect(open).toHaveBeenCalledTimes(3)
  for (const url of ['file:///etc/passwd', 'vscode://file/x', 'javascript:alert(1)', '/https://x'])
    await openInBrowser(url)
  expect(open).toHaveBeenCalledTimes(3)
})
