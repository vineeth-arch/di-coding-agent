// Loads the real main entrypoint as a second instance (no single-instance lock), so only its
// top-level wiring runs and every collaborator can be a stub.
import { expect, mock, test } from 'bun:test'
import { setImmediate } from 'node:timers/promises'

const handlers = {}
const quits = []
let ready = false
const noop = () => {}
const app = {
  isPackaged: false,
  setName: noop,
  setPath: noop,
  getPath: () => '/tmp/unused',
  setAppUserModelId: noop,
  requestSingleInstanceLock: () => false,
  setAsDefaultProtocolClient: noop,
  isReady: () => ready,
  whenReady: () => Promise.resolve(),
  quit: () => quits.push('quit'),
  on: (name, handler) => (handlers[name] = handler),
}
let finishStop
const stops = []
let launcherTeardowns = 0

const stubs = {
  electron: { app, BrowserWindow: class {}, Menu: {}, dialog: {}, ipcMain: {}, nativeTheme: {}, powerMonitor: { on: (name, handler) => (handlers[name] = handler) }, screen: {}, session: {}, shell: {} },
  '../assets/jaz-icon-1024.png?asset': { default: '' },
  './backend': {
    onBackendKeyChange: noop,
    startLocalBackend: noop,
    stopLocalBackend: () => stops.push('fire-and-forget'),
    terminateLocalBackend: (options) => {
      stops.push(options)
      return new Promise((resolve) => (finishStop = resolve))
    },
  },
  './backendIpc': { registerBackendIpc: noop },
  '@main/browserNavigation': { attachBrowserNavigationCommands: noop, attachBrowserNavigationShortcuts: noop },
  '@main/browserCloseShortcut': { attachBrowserCloseShortcut: noop },
  '@main/browserPopups': { attachWindowOpenHandler: noop },
  './diagnostics': { attachWindowLifecycle: noop, installMainDiagnostics: noop },
  './credentialEncryption': { installCredentialEncryption: noop },
  './dictation': { registerDictation: noop },
  './permissions': { configureAppPermissions: noop, trustedWindow: noop, trustedWindowListener: noop },
  './oidcProtocol': { createOidcCallbackGate: () => ({ clear: noop }), extractOidcCallbackArg: noop },
  './notifications': { createNotifications: () => ({ stop: noop }) },
  './notchHelper': { notchAccess: noop, shareFocus: noop },
  './previewFind': { attachPreviewFindShortcuts: noop },
  '@main/claudeVoice': { installClaudeVoice: noop },
  '@main/computerControl': { installComputerControl: noop },
  '@main/systemPermissions': { installSystemPermissions: noop },
  '@main/browserControl': { installBrowserControl: noop },
  '@main/browserProfileImport': { installBrowserProfileImport: noop },
  '@main/previewSession': { attachPreviewWebviews: noop, canOpenPreviewURL: noop, configureBrowserSessions: noop, openPreviewURL: noop, previewHostPreferences: noop, setPreviewURLTarget: noop },
  '@main/browserPasswords': { installBrowserPasswords: noop },
  '@main/browserDownloads': { installBrowserDownloads: noop },
  './spotlight': {
    setupLauncher: noop,
    teardownLauncher: () => {
      if (!ready) throw new Error('globalShortcut cannot be used before the app is ready')
      launcherTeardowns++
    },
  },
  './voiceOverlay': { attachVoiceOverlay: noop },
  './updater': { createUpdateController: () => ({}) },
  '@main/connectionSession': { createConnectionSession: () => ({}) },
  '@main/fileActions': { installDroppedFileInspection: noop, installFileActions: noop },
  '@main/claudeConfigFiles': { installClaudeConfigFiles: noop },
  '@main/contextMenu': { attachContextMenu: noop },
  '@main/localBackendTransport': { configureLocalBackendTransport: noop, registerLocalBackendTransport: noop },
  '@main/desktopApps': { installDesktopApps: noop },
  '@main/desktopAppLaunchers': { SHIM_LAUNCH_ARG: '--shim', appLaunchArg: noop },
  '@main/holdToQuit': { installHoldToQuit: () => noop },
  '@main/assistant': { createAssistant: () => ({ teardown: noop, dispatch: noop }) },
}
for (const [name, exports] of Object.entries(stubs)) mock.module(name, () => exports)
await import('./index')

const quitEvent = () => {
  const event = { prevented: false, preventDefault: () => (event.prevented = true) }
  return event
}

test('quitting before the app is ready does not touch global shortcuts', () => {
  expect(() => handlers['before-quit'](quitEvent())).not.toThrow()
  expect(launcherTeardowns).toBe(0)
})

test('quitting waits up to 20 s for the backend, then quits', async () => {
  quits.length = 0
  expect(stops).toEqual([{ timeoutMs: 20_000, forceTimeoutMs: 1_000 }])
  const again = quitEvent()
  handlers['before-quit'](again)
  expect(again.prevented).toBe(true)
  expect(stops).toHaveLength(1)
  expect(quits).toHaveLength(0)
  finishStop()
  await setImmediate()
  expect(quits).toEqual(['quit'])
  const last = quitEvent()
  handlers['before-quit'](last)
  expect(last.prevented).toBe(false)
})

test('logging out or shutting down the Mac is never held up', async () => {
  await import('./index?system-ending')
  await setImmediate()
  handlers.shutdown()
  const event = quitEvent()
  handlers['before-quit'](event)
  expect(event.prevented).toBe(false)
  expect(stops).toHaveLength(2)
})
