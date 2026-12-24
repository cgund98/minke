import { expect, test } from 'vitest'
import { handedFiles } from './handed-files'

test('tells folders from files', () => {
  const file = new File(['x'], 'a.txt')
  const item = (isDirectory: boolean, name: string, content: File | null) => ({
    getAsFile: () => content,
    webkitGetAsEntry: () => ({ isDirectory, name })
  })
  const items = [
    item(false, 'a.txt', file),
    item(true, 'src', new File([], 'src')),
    { getAsFile: () => null, webkitGetAsEntry: () => null } // A text.
  ]
  expect(handedFiles({ items } as unknown as DataTransfer)).toEqual({
    files: [file],
    folders: ['src']
  })
})
