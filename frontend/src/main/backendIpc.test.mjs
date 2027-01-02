import { expect, mock, test } from 'bun:test'
import { existsSync, mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

const dir = join(mkdtempSync(join(tmpdir(), 'dia-ipc-')), 'logs')
const handlers = new Map()
const windows = []
const opened = []
let listener
let status = { state: 'stopped' }
mock.module('electron', () => ({
  BrowserWindow: { getAllWindows: () => windows },
  ipcMain: { handle: (name, handler) => handlers.set(name, handler) },
  shell: { openPath: async (path) => (opened.push(path), '') },
}))
mock.module('./backend', () => ({ getBackendStatus: () => status, onBackendStatus: (handler) => (listener = handler) }))
mock.module('./diagnostics', () => ({ logsDir: () => dir }))
mock.module('./permissions', () => ({
  trustedWindow: (event) => {
    if (!event.trusted) throw new Error('requires a trusted Design Insaeit Agent window')
  },
}))
const { registerBackendIpc } = await import('./backendIpc')

test('every window, including a later one, hears status and can ask for it', async () => {
  registerBackendIpc()
  const sent = []
  const open = (id) => windows.push({ webContents: { send: (...args) => sent.push([id, ...args]) } })
  open(1)
  status = { state: 'restarting', attempt: 1 }
  listener(status)
  open(2)
  expect(handlers.get('jaz:get-backend-status')({ trusted: true })).toBe(status)
  status = { state: 'ready' }
  listener(status)
  expect(sent.map(([id, channel, value]) => [id, channel, value.state])).toEqual([
    [1, 'jaz:backend-status', 'restarting'],
    [1, 'jaz:backend-status', 'ready'],
    [2, 'jaz:backend-status', 'ready'],
  ])
  expect(() => handlers.get('jaz:get-backend-status')({})).toThrow('trusted')
  await expect(async () => handlers.get('jaz:open-logs')({})).toThrow('trusted')
  await handlers.get('jaz:open-logs')({ trusted: true })
  expect(opened).toEqual([dir])
  expect(existsSync(dir)).toBe(true)
  rmSync(join(dir, '..'), { recursive: true, force: true })
})
