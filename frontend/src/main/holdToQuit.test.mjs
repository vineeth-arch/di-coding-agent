import { afterAll, beforeEach, expect, mock, setSystemTime, test } from 'bun:test'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

const userData = mkdtempSync(join(tmpdir(), 'hold-to-quit-'))
let quits = 0
let hints = []
let keyboard = {}
let setting
mock.module('electron', () => ({
  app: { getPath: () => userData, quit: () => quits++ },
  ipcMain: { handle: (_channel, handler) => (setting = handler) },
  systemPreferences: { getUserDefault: (key) => keyboard[key] ?? 0 },
  BrowserWindow: class {
    constructor() {
      this.destroyed = false
      hints.push(this)
    }
    setIgnoreMouseEvents() {}
    setVisibleOnAllWorkspaces() {}
    loadURL(url) {
      this.text = decodeURIComponent(url)
    }
    once() {}
    isDestroyed() {
      return this.destroyed
    }
    destroy() {
      this.destroyed = true
    }
  },
}))
mock.module('./permissions', () => ({ trustedWindow: () => {} }))
const { installHoldToQuit } = await import('./holdToQuit')

afterAll(() => {
  setSystemTime()
  rmSync(userData, { recursive: true, force: true })
})

beforeEach(() => {
  rmSync(join(userData, 'hold-to-quit.json'), { force: true })
  quits = 0
  hints = []
  keyboard = {}
})

// Menu shortcut activations at the given millisecond offsets, as macOS delivers a held or tapped ⌘Q.
function pressAt(press, ...times) {
  for (const time of times) {
    setSystemTime(new Date(1_000_000 + time))
    press(true)
  }
}

const repeats = (delay, interval, until) => [0, ...Array.from({ length: Math.floor((until - delay) / interval) + 1 }, (_, i) => delay + i * interval)]

test('a tap shows the hint and does not quit', () => {
  pressAt(installHoldToQuit(), 0)
  expect(quits).toBe(0)
  expect(hints).toHaveLength(1)
  expect(hints[0].text).toContain('Hold ⌘Q to quit')
})

test('holding for about a second quits', () => {
  const press = installHoldToQuit()
  pressAt(press, ...repeats(500, 83, 920))
  expect(quits).toBe(0)
  pressAt(press, 1000)
  expect(quits).toBe(1)
  expect(hints.every((hint) => hint.destroyed)).toBe(true)
})

test('repeated taps do not add up to a hold', () => {
  const press = installHoldToQuit()
  pressAt(press, 0, 1100)
  pressAt(press, 4000, 5500, 7000, 8500)
  expect(quits).toBe(0)
})

test('a slow key repeat setting still quits on hold', () => {
  keyboard = { InitialKeyRepeat: 120, KeyRepeat: 90 }
  pressAt(installHoldToQuit(), 0, 1800, 3150)
  expect(quits).toBe(1)
})

test('with key repeat off a hold cannot be seen, so the shortcut quits at once', () => {
  keyboard = { KeyRepeat: 300000 }
  pressAt(installHoldToQuit(), 0)
  expect(quits).toBe(1)
  expect(hints).toHaveLength(0)
})

test('choosing Quit from the menu quits at once without a hint', () => {
  installHoldToQuit()(false)
  expect(quits).toBe(1)
  expect(hints).toHaveLength(0)
})

test('the setting is on by default, and off is remembered and quits on a tap', () => {
  installHoldToQuit()
  expect(setting({})).toBe(true)
  expect(setting({}, false)).toBe(false)
  const press = installHoldToQuit()
  expect(setting({})).toBe(false)
  pressAt(press, 0)
  expect(quits).toBe(1)
  expect(hints).toHaveLength(0)
})
