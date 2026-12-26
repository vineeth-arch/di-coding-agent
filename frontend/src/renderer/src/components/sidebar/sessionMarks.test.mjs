import { expect, mock, test } from 'bun:test'

// Bun keeps module mocks for the rest of the run, so each one keeps the real exports other files import.
const toast = await import('@/components/ui/toast')
const sessions = await import('@/lib/api/sessions')
const invalidate = await import('@/lib/query/invalidate')
mock.module('@/components/ui/toast', () => ({ ...toast, useToast: () => () => {} }))
let echo = (_id, mark) => ({ user_mark: mark })
mock.module('@/lib/api/sessions', () => ({ ...sessions, setSessionMark: async (id, mark) => echo(id, mark) }))
mock.module('@/lib/query/invalidate', () => ({ ...invalidate, invalidateSessionLists: () => {} }))

const store = new Map()
globalThis.localStorage = {
  getItem: (key) => store.get(key) ?? null,
  setItem: (key, value) => store.set(key, String(value)),
  removeItem: (key) => store.delete(key),
}

const { migrateLegacyMarks, threadIdFromPath, writeMark } = await import('./sessionMarks')

test('moves valid browser-saved marks onto threads once, then drops the key', async () => {
  store.set('dicoding.sessionMarks.v1', JSON.stringify({ t1: 'done', t2: 'bogus', t3: 'blocked' }))
  const saved = []
  const count = await migrateLegacyMarks({}, async (id, mark) => saved.push([id, mark]))
  expect(count).toBe(2)
  expect(saved.sort()).toEqual([['t1', 'done'], ['t3', 'blocked']])
  expect(store.has('dicoding.sessionMarks.v1')).toBe(false)
  expect(await migrateLegacyMarks({}, async () => saved.push('again'))).toBe(0)
})

test('reads the open thread id from the route', () => {
  expect(threadIdFromPath('/sessions/abc123')).toBe('abc123')
  expect(threadIdFromPath('/sessions/abc123/files')).toBe('abc123')
  expect(threadIdFromPath('/new')).toBeNull()
})

test('a save the backend does not echo back fails loudly instead of vanishing', async () => {
  await expect(writeMark({}, 't1', 'done')).resolves.toBeUndefined()
  echo = () => ({}) // an older backend that drops user_mark
  await expect(writeMark({}, 't1', 'done')).rejects.toThrow('out of date')
  echo = (_id, mark) => ({ user_mark: mark })
})
