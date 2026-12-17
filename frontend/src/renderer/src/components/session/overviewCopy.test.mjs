import { expect, test } from 'bun:test'
import { copyText, markdownFileName } from './overviewCopy.ts'

test('markdownFileName cleans titles', () => {
  expect(markdownFileName('Fix: a/b?*  "c"')).toBe('Fix-ab-c.md')
  expect(markdownFileName('  ..hi.. ')).toBe('hi.md')
  expect(markdownFileName('///')).toBe('thread.md')
  expect(markdownFileName('')).toBe('thread.md')
  expect(markdownFileName('a\u0001b')).toBe('ab.md')
  const long = markdownFileName('x'.repeat(200))
  expect(long).toBe(`${'x'.repeat(80)}.md`)
})

test('copyText with text writes it directly', async () => {
  const written = []
  globalThis.navigator = { clipboard: { writeText: async (t) => void written.push(t) } }
  expect(await copyText('hello', async () => 'never')).toBe(true)
  expect(written).toEqual(['hello'])
})

test('copyText without text uses ClipboardItem once', async () => {
  let calls = 0
  globalThis.ClipboardItem = class { constructor(items) { this.items = items } }
  globalThis.navigator = { clipboard: { write: async (items) => { calls++; await items[0].items['text/plain'] } } }
  expect(await copyText(undefined, async () => 'late')).toBe(true)
  expect(calls).toBe(1)
  globalThis.navigator = { clipboard: { write: async () => { throw new Error('no') } } }
  expect(await copyText(undefined, async () => 'late')).toBe(false)
})
