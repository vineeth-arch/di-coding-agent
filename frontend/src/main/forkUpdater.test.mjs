import { expect, mock, test } from 'bun:test'

mock.module('electron', () => ({ app: { getVersion: () => '0.1.5' } }))
const { isNewer } = await import('./forkUpdater')

test('isNewer compares release tags numerically', () => {
  expect(isNewer('v0.1.10', '0.1.9')).toBe(true)
  expect(isNewer('0.2.0', '0.1.99')).toBe(true)
  expect(isNewer('v0.1.5', '0.1.5')).toBe(false)
  expect(isNewer('0.1.4', '0.1.5')).toBe(false)
})
