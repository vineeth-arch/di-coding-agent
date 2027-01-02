import { afterEach, beforeEach, expect, test } from 'bun:test'
import { readDiffComments, removeDiffComments, saveDiffComment } from './diffCommentStore'

const original = globalThis.localStorage
const items = new Map()
beforeEach(() => {
  items.clear()
  globalThis.localStorage = {
    getItem: (key) => items.get(key) ?? null,
    setItem: (key, value) => items.set(key, value),
    removeItem: (key) => items.delete(key),
  }
})
afterEach(() => {
  globalThis.localStorage = original
})

const comment = (id, body = 'why?', lines = ['const a = 1']) => ({ id, path: 'a.ts', side: 'new', start: 1, end: 1, lines, body })
const stored = () => [...items.values()].join('')

// A fresh module is what the app has after a reload.
const reloaded = async () => (await import(`./diffCommentStore.ts?reload=${Math.random()}`)).readDiffComments

test('comments survive a reload, apart per thread and repository, and can be edited and removed', async () => {
  saveDiffComment('t1:', comment('1'))
  saveDiffComment('t1:', comment('2'))
  saveDiffComment('t1:web', comment('3'))
  saveDiffComment('t1:', comment('1', 'edited'))
  const read = await reloaded()
  expect(read('t1:').map((c) => [c.id, c.body])).toEqual([['1', 'edited'], ['2', 'why?']])
  expect(read('t1:web').map((c) => c.id)).toEqual(['3'])
  expect(read('t2:')).toEqual([])
  removeDiffComments('t1:', ['1', '2'])
  expect(readDiffComments('t1:')).toEqual([])
  expect((await reloaded())('t1:')).toEqual([])
})

test('a comment or a commented line holding a key stays in memory and off disk', async () => {
  const key = `sk-${'a1'.repeat(16)}`
  saveDiffComment('t3:', comment('plain'))
  saveDiffComment('t3:', comment('body', `use ${key}`))
  saveDiffComment('t3:', comment('line', 'rotate this', [`const k = "${key}"`]))
  expect(readDiffComments('t3:').map((c) => c.id)).toEqual(['plain', 'body', 'line'])
  expect(stored()).not.toContain(key)
  expect((await reloaded())('t3:').map((c) => c.id)).toEqual(['plain'])
})
