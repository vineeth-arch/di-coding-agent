import { beforeEach, expect, test } from 'bun:test'
import { saveDiffComment } from './diffCommentStore'
import { discardThreadDrafts, isStashKey, readStash, toggleStash } from './stash'
import { readStoredDraft, writeStoredDraft } from './useComposerDraft'

const items = new Map()
beforeEach(() => {
  items.clear()
  globalThis.localStorage = {
    getItem: (key) => items.get(key) ?? null,
    setItem: (key, value) => items.set(key, value),
    removeItem: (key) => items.delete(key),
  }
})

const draft = (text, tokens = []) => ({ text, tokens: new Map(tokens.map((t) => [t.display, t])) })
const empty = draft('')

test('the shortcut puts text aside per thread and brings it back from an empty box', () => {
  const token = { trigger: '@', display: '@a.ts', expansion: '/repo/a.ts' }
  const typed = draft('look at @a.ts', [token])
  expect(toggleStash('one', typed)).toEqual({ next: empty })
  expect(readStash('two')).toBeNull()
  expect(toggleStash('two', empty)).toBeNull()
  // Read from storage, as after a restart.
  expect(readStash('one').text).toBe('look at @a.ts')
  expect(toggleStash('one', empty)).toEqual({ next: typed })
  expect(readStash('one')).toBeNull()
})

test('a second stash never overwrites the first', () => {
  toggleStash('one', draft('first'))
  expect(toggleStash('one', draft('second')).refused).toBeString()
  expect(readStash('one').text).toBe('first')
})

test('text with a key is not stashed', () => {
  const key = 'ghp' + '_' + 'Ab3dEf9GhJ2kLm5NpQ7rSt1UvW4xYz8'
  expect(toggleStash('secret', draft(key)).refused).toBeString()
  expect(readStash('secret')).toBeNull()
  expect([...items.values()].join('')).not.toContain(key)
})

test('the shortcut is Command or Control, Shift and X', () => {
  const press = { key: 'X', shiftKey: true, metaKey: true }
  expect(isStashKey(press)).toBe(true)
  expect(isStashKey({ ...press, metaKey: false, ctrlKey: true })).toBe(true)
  expect(isStashKey({ ...press, shiftKey: false })).toBe(false)
  expect(isStashKey({ ...press, altKey: true })).toBe(false)
  expect(isStashKey({ ...press, isComposing: true })).toBe(false)
})

test('a deleted thread leaves no draft, stash or diff comments', () => {
  const key = 'jaz.sessionDraft.gone'
  toggleStash(key, draft('aside'))
  writeStoredDraft(key, 'local', draft('typed'))
  saveDiffComment('gone:', { id: '1', path: 'a.ts', side: 'new', start: 1, end: 1, lines: ['a'], body: 'why?' })
  expect(readStoredDraft('jaz.diffComments:gone:', 'local')).not.toBeNull()
  discardThreadDrafts('gone')
  expect(readStash(key)).toBeNull()
  expect(readStoredDraft(key, 'local')).toBeNull()
  expect(readStoredDraft('jaz.diffComments:gone:', 'local')).toBeNull()
})
