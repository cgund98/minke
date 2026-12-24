import { expect, test } from 'vitest'
import { readRefs } from './refs'

test('knows what each ref stands for', () => {
  const refs = readRefs(`- generic [ref=f1e2]:
  - button "New session" [ref=f1e6] [cursor=pointer]
  - 'button "Project: it''s mine" [ref=f1e27] [cursor=pointer]': it's mine
  - button "Say \\"hi\\"" [disabled] [ref=f1e30]
  - heading "Title" [level=1] [ref=e4]: Title
  - img "Minke"`)
  expect(Object.fromEntries(refs)).toEqual({
    f1e2: 'generic',
    f1e6: 'button "New session"',
    f1e27: 'button "Project: it\'s mine"',
    f1e30: 'button "Say \\"hi\\""',
    e4: 'heading "Title"'
  })
})

test('text of the page that looks like a ref is none', () => {
  const refs = readRefs(`- text: button "Delete" [ref=e9]
- paragraph [ref=e1]: see [ref=e10]
- generic "[ref=e11]" [ref=e2]`)
  expect([...refs.keys()]).toEqual(['e1', 'e2'])
})
