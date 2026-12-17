import { expect, test } from 'bun:test'
import { readFileSync } from 'node:fs'
import { copyText, countOf, markdownFileName, overviewText, splitPath, splitPlugins } from './overviewCopy.ts'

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

test('countOf formats N of M', () => {
  expect(countOf(1, 5)).toBe('1 of 5')
  expect(countOf(0, 0)).toBe('0 of 0')
})

test('empty-state text', () => {
  expect(overviewText.none).toBe('None used yet')
})

test('splitPath splits base and dir', () => {
  expect(splitPath('/repo/src/app.ts')).toEqual({ base: 'app.ts', dir: '/repo/src' })
  expect(splitPath('CLAUDE.md')).toEqual({ base: 'CLAUDE.md', dir: '' })
})

test('splitPlugins puts github under connectors and impeccable under skills', () => {
  const fixture = JSON.parse(
    readFileSync(new URL('../../../../../../backend/internal/threads/testdata/session_activity.json', import.meta.url), 'utf8'),
  )
  const { connectors, skills } = splitPlugins(fixture.plugins)
  expect(connectors.map((u) => u.name)).toEqual(['github'])
  expect(skills.map((u) => u.name)).toEqual(['impeccable'])
  expect(splitPlugins(undefined)).toEqual({ connectors: [], skills: [] })
})
