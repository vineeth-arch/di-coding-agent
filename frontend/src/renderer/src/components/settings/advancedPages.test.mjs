import { expect, test } from 'bun:test'
import { showAdvancedPages, setShowAdvancedPages } from './sections'

// The key the earlier "experimental features" switch wrote. It defaulted on and
// only ever stored an explicit "false".
const KEY = 'jaz.experimentalFeatures.enabled'

function storage(initial = {}) {
  const map = new Map(Object.entries(initial))
  globalThis.window = {
    localStorage: {
      getItem: (key) => map.get(key) ?? null,
      setItem: (key, value) => map.set(key, value),
      removeItem: (key) => map.delete(key),
    },
    dispatchEvent: () => true,
  }
  return map
}

test('advanced pages are off for new installs and stay off for those who turned the old switch off', () => {
  storage()
  expect(showAdvancedPages()).toBe(false)
  storage({ [KEY]: 'false' })
  expect(showAdvancedPages()).toBe(false)
  delete globalThis.window
})

test('turning advanced pages on and off persists', () => {
  const map = storage({ [KEY]: 'false' })
  setShowAdvancedPages(true)
  expect(showAdvancedPages()).toBe(true)
  setShowAdvancedPages(false)
  expect(showAdvancedPages()).toBe(false)
  expect([...map.values()]).not.toContain('true')
  delete globalThis.window
})
