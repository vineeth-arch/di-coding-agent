import { expect, test } from 'bun:test'

const stored = new Map()
let reloads = 0
let blocked = false
globalThis.sessionStorage = {
  getItem: (key) => stored.get(key) ?? null,
  setItem: (key, value) => {
    if (blocked) throw new Error('SecurityError')
    stored.set(key, value)
  },
}
globalThis.window = { location: { reload: () => reloads++ } }

// Each import is a freshly loaded page sharing the same session storage.
const page = async (name) => (await import(`./chunkReload.ts?${name}`)).reloadOnce

test('a failed chunk reloads the page once and never loops', async () => {
  const first = await page('first')
  expect(first()).toBe(true)
  // The same failure reports itself twice before the page goes away.
  expect(first()).toBe(true)
  expect(reloads).toBe(1)
  expect((await page('second'))()).toBe(false)
  expect(reloads).toBe(1)
})

test('without session storage it does not reload, since nothing would stop a loop', async () => {
  stored.clear()
  blocked = true
  expect((await page('blocked'))()).toBe(false)
  expect(reloads).toBe(1)
})
