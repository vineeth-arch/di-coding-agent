import { expect, mock, spyOn, test } from 'bun:test'
import { spawnSync } from 'node:child_process'
import { EventEmitter } from 'node:events'
import { fileURLToPath, pathToFileURL } from 'node:url'

if (process.env.JAZ_UPDATER_TEST_CHILD === '1') {
  const app = { isPackaged: true }
  const powerMonitor = new EventEmitter()
  const autoUpdater = new EventEmitter()
  const nativeAutoUpdater = new EventEmitter()
  const handlers = new Map()
  const sent = []
  const timers = []
  let now = 0
  let checks = 0
  let terminate = async () => {}
  autoUpdater.checkForUpdates = () => {
    checks += 1
    return Promise.resolve(null)
  }
  mock.module('electron', () => ({ app, powerMonitor, autoUpdater: nativeAutoUpdater, ipcMain: { handle: (name, handler) => handlers.set(name, handler) } }))
  mock.module('electron-updater', () => ({ autoUpdater }))
  mock.module('./backend', () => ({ terminateLocalBackend: (...args) => terminate(...args) }))
  const { createUpdateController } = await import('./updater')
  const { getTrustedRendererPath } = await import('./permissions')
  const mainFrame = { url: pathToFileURL(getTrustedRendererPath()).href }
  const trusted = { sender: { id: 1, getType: () => 'window', mainFrame }, senderFrame: mainFrame }

  function schedule(callback, delay, repeat) {
    timers.push({ callback, at: now + delay, repeat })
    return { unref() {} }
  }
  globalThis.setTimeout = (callback, delay) => schedule(callback, delay, 0)
  globalThis.setInterval = (callback, delay) => schedule(callback, delay, delay)

  async function advance(ms) {
    const target = now + ms
    for (;;) {
      const next = timers.filter((timer) => timer.at <= target).sort((a, b) => a.at - b.at)[0]
      if (!next) break
      now = next.at
      next.at = next.repeat ? next.at + next.repeat : Infinity
      next.callback()
      await Promise.resolve()
    }
    now = target
  }

  test('upstream update discovery stays disabled: no timers, wake hooks or electron-updater checks', async () => {
    const timerCount = timers.length
    const resumeCount = powerMonitor.listenerCount('resume')
    const controller = createUpdateController(() => ({ webContents: { send: (...args) => sent.push(args) } }))
    controller.start()
    controller.start()
    await advance(600_000)
    powerMonitor.emit('resume')
    expect(checks).toBe(0)
    expect(timers).toHaveLength(timerCount)
    expect(powerMonitor.listenerCount('resume')).toBe(resumeCount)
    expect(sent).toEqual([])
    controller.checkForUpdates()
    expect(checks).toBe(0)
    expect(sent.at(-1)).toEqual(['jaz:update-status', { state: 'error', message: expect.stringContaining('upstream Jaz updates are disabled') }])
  })

  test('development apps do not start background update checks', () => {
    app.isPackaged = false
    const timerCount = timers.length
    const resumeCount = powerMonitor.listenerCount('resume')
    createUpdateController(() => null).start()
    expect(timers).toHaveLength(timerCount)
    expect(powerMonitor.listenerCount('resume')).toBe(resumeCount)
  })

  test('install IPC refuses to install, never terminates the backend and still requires a trusted frame', () => {
    app.isPackaged = true
    const controller = createUpdateController(() => ({ webContents: { send: (...args) => sent.push(args) } }))
    controller.start()
    controller.registerIpc()
    const install = (event = trusted) => handlers.get('jaz:install-update')(event)
    const getStatus = (event = trusted) => handlers.get('jaz:get-update-status')(event)
    let terminated = 0
    terminate = async () => { terminated += 1 }
    let installs = 0
    autoUpdater.quitAndInstall = () => { installs += 1 }
    const subframe = { ...trusted, senderFrame: { ...mainFrame } }
    expect(() => install(subframe)).toThrow('trusted Jaz window')
    expect(() => getStatus(subframe)).toThrow('trusted Jaz window')
    expect(getStatus()).toEqual({ state: 'idle' })
    const refusal = install()
    expect(refusal).toEqual({ ok: false, error: expect.stringContaining('upstream Jaz updates are disabled') })
    expect(install()).toEqual(refusal)
    autoUpdater.emit('update-downloaded', { version: '0.0.159' })
    expect(install()).toEqual(refusal)
    expect(getStatus()).toEqual({ state: 'idle' })
    expect(terminated).toBe(0)
    expect(installs).toBe(0)
    const reloaded = []
    controller.sendStatusTo({ webContents: { send: (...args) => reloaded.push(args) } })
    expect(reloaded).toEqual([])
  })
} else {
  test('desktop updater scheduling in an isolated Electron fixture', () => {
    const result = spawnSync(process.execPath, ['test', fileURLToPath(import.meta.url)], {
      env: { ...process.env, JAZ_UPDATER_TEST_CHILD: '1' },
      encoding: 'utf8',
      timeout: 10_000,
    })
    expect({ status: result.status, error: result.error?.message, output: result.status ? result.stderr : '' })
      .toEqual({ status: 0, error: undefined, output: '' })
  })
}
