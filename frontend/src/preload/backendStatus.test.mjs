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

test('the renderer can read, follow and open the logs of the backend', async () => {
  const listeners = new Map()
  const invoked = []
  let api
  const electron = {
    contextBridge: { exposeInMainWorld: (name, value) => { if (name === 'jaz') api = value } },
    ipcRenderer: {
      invoke: async (channel) => invoked.push(channel),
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
