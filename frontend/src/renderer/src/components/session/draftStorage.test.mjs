import { beforeEach, expect, test } from 'bun:test'
import { subscribeComposerDraft } from './composerDraftChanges'
import { appendToDraft, discardDraft, readStoredDraft, writeStoredDraft } from './useComposerDraft'

let broken = false
function memoryStorage() {
  const items = new Map()
  return {
    items,
    getItem: (key) => {
      if (broken) throw new Error('SecurityError')
      return items.get(key) ?? null
    },
    setItem: (key, value) => {
      if (broken) throw new Error('QuotaExceededError')
      items.set(key, value)
    },
    removeItem: (key) => items.delete(key),
  }
}

const draft = (text) => ({ text, tokens: new Map() })
const onDisk = (storage) => [...storage.items.values()].join('')
const key = 'ghp' + '_' + 'Ab3dEf9GhJ2kLm5NpQ7rSt1UvW4xYz8'

beforeEach(() => {
  broken = false
  globalThis.localStorage = memoryStorage()
  globalThis.sessionStorage = memoryStorage()
})

test('a storage that throws never blocks typing or loses the text while the app is open', () => {
  broken = true
  const seen = []
  const stop = subscribeComposerDraft('local', 'thrown', (change) => seen.push(change.value.text))
  writeStoredDraft('thrown', 'local', draft('still typing'))
  appendToDraft('thrown', 'more', 'local')
  stop()
  expect(seen).toEqual(['still typing', 'still typing\n\nmore'])
  expect(readStoredDraft('thrown', 'local').text).toBe('still typing\n\nmore')
})

test('a draft holding a key stays off disk but survives switching threads', () => {
  writeStoredDraft('held', 'local', draft('use ' + key.slice(0, 8)))
  writeStoredDraft('held', 'local', draft('use ' + key))
  expect(onDisk(localStorage)).not.toContain('ghp')
  expect(readStoredDraft('held', 'local').text).toBe('use ' + key)
  appendToDraft('held', 'line 4', 'local')
  expect(readStoredDraft('held', 'local').text).toBe(`use ${key}\n\nline 4`)
  // Removed from outside, as the new-chat page does after sending.
  localStorage.removeItem('held')
  expect(readStoredDraft('held', 'local')).toBeNull()
})

test('the oldest drafts are dropped once they outgrow the limit, never the one being typed', () => {
  const big = 'x'.repeat(200_000)
  for (const name of ['a', 'b']) writeStoredDraft(name, 'local', draft(big))
  writeStoredDraft('a', 'local', draft(big + '!'))
  writeStoredDraft('c', 'local', draft(big))
  expect(['a', 'b', 'c'].map((name) => localStorage.items.has(name))).toEqual([true, false, true])
  writeStoredDraft('huge', 'local', draft(big.repeat(4)))
  expect(localStorage.items.has('huge')).toBe(true)
})

test('many small drafts are bounded too, and a discarded draft is forgotten', () => {
  for (let i = 0; i < 205; i++) writeStoredDraft(`d${i}`, 'local', draft('x'))
  expect(localStorage.items.has('d0')).toBe(false)
  expect(localStorage.items.has('d204')).toBe(true)
  discardDraft('d204', 'local')
  expect(readStoredDraft('d204', 'local')).toBeNull()
})
