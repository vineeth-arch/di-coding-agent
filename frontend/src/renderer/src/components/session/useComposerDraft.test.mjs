import { afterEach, beforeEach, expect, test } from 'bun:test'
import { subscribeComposerDraft } from './composerDraftChanges'
import { appendToDraft } from './useComposerDraft'

const original = globalThis.sessionStorage
beforeEach(() => {
  const items = new Map()
  globalThis.sessionStorage = {
    getItem: (key) => items.get(key) ?? null,
    setItem: (key, value) => items.set(key, value),
    removeItem: (key) => items.delete(key),
  }
})
afterEach(() => {
  globalThis.sessionStorage = original
})

test('appending to a draft keeps what was typed and tells an open composer', () => {
  const token = { trigger: '@', display: '@a.ts', expansion: '/repo/a.ts' }
  sessionStorage.setItem('draft', JSON.stringify({ text: 'look at @a.ts\n', tokens: [token] }))
  const seen = []
  const stop = subscribeComposerDraft('session', 'draft', (change) => seen.push(change.value.text))
  appendToDraft('draft', 'line 4: rename this')
  stop()
  expect(seen).toEqual(['look at @a.ts\n\nline 4: rename this'])
  expect(JSON.parse(sessionStorage.getItem('draft'))).toEqual({ text: seen[0], tokens: [token] })
})

test('appending to an empty draft adds no blank lines', () => {
  appendToDraft('draft', 'first')
  expect(JSON.parse(sessionStorage.getItem('draft')).text).toBe('first')
})
