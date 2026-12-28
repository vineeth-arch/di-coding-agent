import { expect, test } from 'bun:test'
import { build } from 'bun'
import { createRequire } from 'node:module'
import { fileURLToPath } from 'node:url'

const result = await build({
  entrypoints: [fileURLToPath(new URL('./index.ts', import.meta.url))],
  target: 'node',
  format: 'cjs',
  external: ['electron'],
})
if (!result.success) throw new AggregateError(result.logs)
const source = await result.outputs[0].text()

function load(invoke) {
  const listeners = new Map()
  let api
  const electron = {
    contextBridge: { exposeInMainWorld: (name, value) => { if (name === 'jaz') api = value } },
    ipcRenderer: {
      invoke,
      send() {},
      sendSync: () => ({}),
      on: (channel, listener) => listeners.set(channel, listener),
      removeListener: (channel, listener) => listeners.get(channel) === listener && listeners.delete(channel),
    },
    webFrame: {},
    webUtils: {},
  }
  const nodeRequire = createRequire(import.meta.url)
  const windowStub = { addEventListener() {}, removeEventListener() {} }
  new Function('require', 'module', 'exports', 'window', 'document', source)(
    (name) => (name === 'electron' ? electron : nodeRequire(name)), { exports: {} }, {}, windowStub, windowStub,
  )
  return { api, listeners }
}

test('the renderer can read, follow and open the logs of the backend', async () => {
  const invoked = []
  const { api, listeners } = load(async (channel) => invoked.push(channel))
  await api.getBackendStatus()
  await api.openLogs()
  expect(invoked).toEqual(['jaz:get-backend-status', 'jaz:open-logs'])
  const seen = []
  const stop = api.onBackendStatus((status) => seen.push(status))
  listeners.get('jaz:backend-status')({}, { state: 'ready' })
  stop()
  expect(seen).toEqual([{ state: 'ready' }])
  expect(listeners.has('jaz:backend-status')).toBe(false)
})

test('an error from the main process reaches people without Electron\'s wrapper', async () => {
  const { api } = load(async (channel) => { throw new Error(`Error invoking remote method '${channel}': Error: Port 5399 is in use`) })
  await expect(api.openLogs()).rejects.toThrow(/^Port 5399 is in use$/)
})
