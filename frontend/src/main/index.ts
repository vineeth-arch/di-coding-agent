import { readFileSync, writeFileSync } from 'node:fs'
import { isAbsolute, join } from 'node:path'
import {
  BrowserWindow,
  Menu,
  type MenuItemConstructorOptions,
  type Rectangle,
  app,
  dialog,
  ipcMain,
  nativeTheme,
  powerMonitor,
  screen,
  session,
  shell,
} from 'electron'
import appIcon from '../assets/jaz-icon-1024.png?asset'
import { onBackendKeyChange, startLocalBackend, terminateLocalBackend } from './backend'
import { registerBackendIpc } from './backendIpc'
import { attachBrowserNavigationCommands, attachBrowserNavigationShortcuts } from '@main/browserNavigation'
import { attachBrowserCloseShortcut } from '@main/browserCloseShortcut'
import { attachWindowOpenHandler } from '@main/browserPopups'
import { attachWindowLifecycle, installMainDiagnostics } from './diagnostics'
import { installCredentialEncryption } from './credentialEncryption'
import { registerDictation } from './dictation'
import { configureAppPermissions, trustedWindow, trustedWindowListener } from './permissions'
import { createOidcCallbackGate, extractOidcCallbackArg } from './oidcProtocol'
import { createNotifications } from './notifications'
import { notchAccess, shareFocus } from './notchHelper'
import { attachPreviewFindShortcuts } from './previewFind'
import { installClaudeVoice } from '@main/claudeVoice'
import { installComputerControl } from '@main/computerControl'
import { installSystemPermissions } from '@main/systemPermissions'
import { installBrowserControl } from '@main/browserControl'
import { installBrowserProfileImport } from '@main/browserProfileImport'
import { attachPreviewWebviews, canOpenPreviewURL, configureBrowserSessions, openPreviewURL, previewHostPreferences, setPreviewURLTarget } from '@main/previewSession'
import { installBrowserPasswords } from '@main/browserPasswords'
import { installBrowserDownloads } from '@main/browserDownloads'
import { setupLauncher, teardownLauncher } from './spotlight'
import type { OpenRouteState } from '@shared/windowKind'
import { attachVoiceOverlay } from './voiceOverlay'
import { createUpdateController } from './updater'
import { createConnectionSession } from '@main/connectionSession'
import { readNodeCloudConfig } from '@shared/cloudConfig'
import { installDroppedFileInspection, installFileActions } from '@main/fileActions'
import { installClaudeConfigFiles } from '@main/claudeConfigFiles'
import { attachContextMenu } from '@main/contextMenu'
import { configureLocalBackendTransport, registerLocalBackendTransport } from '@main/localBackendTransport'
import { installDesktopApps, type DesktopAppsController } from '@main/desktopApps'
import { SHIM_LAUNCH_ARG, appLaunchArg } from '@main/desktopAppLaunchers'
import { createAssistant } from '@main/assistant'
import { installHoldToQuit } from '@main/holdToQuit'
import { extractAssistantDeepLinkArg, parseAssistantDeepLink } from '@shared/assistant'
import { LOCAL_BACKEND_URL } from '@shared/localBackend'

// Matches --color-bg under :root.dark; used as the window paint color before
// the renderer mounts so a dark launch doesn't flash white behind the content.
const DARK_BG = '#141517'

const APP_NAME = app.isPackaged ? 'Design Insaeit Agent' : 'Design Insaeit Agent Dev'

app.setName(APP_NAME)
app.setPath('userData', join(app.getPath('appData'), APP_NAME))
app.setAppUserModelId('com.designinsaeit.dicoding')
registerLocalBackendTransport()
installMainDiagnostics()
installBrowserControl()
installComputerControl()
installClaudeVoice()
if (process.platform === 'darwin') {
  installSystemPermissions()
}
installBrowserProfileImport()
installBrowserPasswords()

const rendererPath = join(__dirname, '../renderer/index.html')

const singleInstanceLock = app.requestSingleInstanceLock()
if (!singleInstanceLock) {
  app.quit()
}

if (app.isPackaged) {
  app.setAsDefaultProtocolClient('dicoding')
}

let mainWindow: BrowserWindow | null = null
let desktopApps: DesktopAppsController | null = null
const oidcGate = createOidcCallbackGate()
const updates = createUpdateController(() => mainWindow)
const notifications = createNotifications(openInMain)
const assistant = createAssistant(
  () => (mainWindow && !mainWindow.isDestroyed() ? mainWindow : null),
  (showOnReady = true) => {
    if (!mainWindow || mainWindow.isDestroyed()) createWindow(showOnReady)
    return mainWindow!
  },
)
const initialAssistantAction = extractAssistantDeepLinkArg(process.argv)
if (initialAssistantAction) void assistant.openLink(initialAssistantAction)
const cloudConfig = readNodeCloudConfig(process.env)
const connectionSession = createConnectionSession({
  rendererPath,
  localEnabled: cloudConfig.localEnabled,
  startLocal: () =>
    startLocalBackend().then((result) => {
      if (result.ok) updates.markBackendHealthy()
      return result
    }),
  stopConsumers: () => notifications.stop(),
})
onBackendKeyChange((key) => connectionSession.refreshLocal(key))

app.on('open-url', (event, url) => {
  event.preventDefault()
  const assistantAction = parseAssistantDeepLink(url)
  if (assistantAction) {
    void assistant.openLink(assistantAction)
    return
  }
  oidcGate.consume(url, mainWindow)
})

app.on('second-instance', (_event, argv) => {
  const assistantAction = extractAssistantDeepLinkArg(argv)
  if (assistantAction) {
    void assistant.openLink(assistantAction)
    return
  }
  const appId = appLaunchArg(argv)
  if (appId && desktopApps) {
    desktopApps.launch(appId)
    return
  }
  const callback = extractOidcCallbackArg(argv)
  if (callback) {
    oidcGate.consume(callback, mainWindow)
    return
  }
  if (mainWindow && !mainWindow.isDestroyed()) {
    if (mainWindow.isMinimized()) mainWindow.restore()
    mainWindow.show()
    mainWindow.focus()
  }
})

function installApplicationMenu(): void {
  if (process.platform !== 'darwin') return
  const pressQuit = installHoldToQuit()
  const template: MenuItemConstructorOptions[] = [
    {
      label: APP_NAME,
      submenu: [
        { role: 'about', label: `About ${APP_NAME}` },
        {
          label: 'Check for Updates...',
          enabled: app.isPackaged,
          click: () => updates.checkForUpdates(),
        },
        { type: 'separator' },
        { role: 'services' },
        { type: 'separator' },
        { role: 'hide', label: `Hide ${APP_NAME}` },
        { role: 'hideOthers' },
        { role: 'unhide' },
        { type: 'separator' },
        // Not the quit role: the shortcut has to be held. Quit from the Dock, logout and the updater bypass this item.
        {
          label: `Quit ${APP_NAME}`,
          accelerator: 'Command+Q',
          click: (_item, _window, event) => pressQuit(event.triggeredByAccelerator === true),
        },
      ],
    },
    {
      label: 'Edit',
      submenu: [
        { role: 'undo' },
        { role: 'redo' },
        { type: 'separator' },
        { role: 'cut' },
        { role: 'copy' },
        { role: 'paste' },
        { role: 'pasteAndMatchStyle' },
        { role: 'delete' },
        { role: 'selectAll' },
      ],
    },
    {
      label: 'View',
      submenu: [
        { role: 'reload' },
        { role: 'forceReload' },
        { role: 'toggleDevTools' },
        { type: 'separator' },
        { role: 'resetZoom' },
        { role: 'zoomIn' },
        { role: 'zoomOut' },
        { type: 'separator' },
        { role: 'togglefullscreen' },
      ],
    },
    {
      label: 'Window',
      submenu: [{ role: 'minimize' }, { role: 'zoom' }, { type: 'separator' }, { role: 'front' }],
    },
  ]
  Menu.setApplicationMenu(Menu.buildFromTemplate(template))
}

function openExternalURL(url: string): void {
  try {
    const parsed = new URL(url)
    if (parsed.protocol === 'http:' || parsed.protocol === 'https:') {
      shell.openExternal(parsed.toString())
    }
  } catch {
    // Ignore malformed renderer input.
  }
}

// Covers every window — main, preview webviews, and per-board windows.
app.on('web-contents-created', (_event, contents) => {
  contents.once('destroyed', () => setPreviewURLTarget(contents, false))
  attachBrowserNavigationShortcuts(contents)
  attachBrowserCloseShortcut(contents)
  attachPreviewFindShortcuts(contents)
  attachContextMenu(contents, { canOpenPreviewURL, openPreviewURL, backendOrigin: () => connectionSession.current().url })
  attachWindowOpenHandler(contents, shell.openExternal, (url) => openPreviewURL(url, contents))
})

function createWindow(showOnReady = true): void {
  const mac = process.platform === 'darwin'
  // Opens filling the screen the pointer is on, under the boot splash.
  const { x, y, width, height } = screen.getDisplayNearestPoint(screen.getCursorScreenPoint()).workArea
  const win = new BrowserWindow({
    title: APP_NAME,
    x,
    y,
    width,
    height,
    minWidth: 940,
    minHeight: 600,
    show: false,
    icon: appIcon,
    // On macOS the window paints the native sidebar material; the renderer
    // keeps the content column opaque and lets the sidebar show through.
    backgroundColor: mac ? '#00000000' : nativeTheme.shouldUseDarkColors ? DARK_BG : '#ffffff',
    ...(mac ? { vibrancy: 'sidebar' as const, visualEffectState: 'followWindow' as const } : {}),
    titleBarStyle: mac ? 'hiddenInset' : 'default',
    trafficLightPosition: { x: 16, y: 24 },
    webPreferences: previewHostPreferences(join(__dirname, '../preload/index.js')),
  })

  mainWindow = win
  connectionSession.attach(win, true)
  assistant.attach(win)
  attachVoiceOverlay(win)
  attachWindowLifecycle(win, {
    label: 'main',
    showOnReady,
    onDidFinishLoad: () => {
      updates.sendStatusTo(win)
      updates.markWindowLoaded()
    },
  })
  attachBrowserNavigationCommands(win)
  win.on('closed', () => {
    if (mainWindow === win) mainWindow = null
  })

  attachPreviewWebviews(win.webContents)

  if (process.env['ELECTRON_RENDERER_URL']) {
    win.loadURL(process.env['ELECTRON_RENDERER_URL'])
  } else {
    win.loadFile(join(__dirname, '../renderer/index.html'))
  }
}

// Deep link from a board window into the main app (e.g. "Open loop").
function openInMain(path: string, state?: OpenRouteState): void {
  if (mainWindow && !mainWindow.isDestroyed()) {
    mainWindow.show()
    mainWindow.focus()
    mainWindow.webContents.send('jaz:open-route', path, state)
    return
  }
  createWindow()
  mainWindow?.webContents.once('did-finish-load', () => {
    mainWindow?.webContents.send('jaz:open-route', path, state)
  })
}

// Board windows: one OS window per board, bounds remembered locally (they are
// device-specific, unlike the board's tile layout which lives in the backend).
const boardWindows = new Map<string, BrowserWindow>()
const boardBoundsFile = (): string => join(app.getPath('userData'), 'board-windows.json')

function loadBoardBounds(): Record<string, Rectangle> {
  try {
    return JSON.parse(readFileSync(boardBoundsFile(), 'utf8')) as Record<string, Rectangle>
  } catch {
    return {}
  }
}

function saveBoardBounds(boardId: string, bounds: Rectangle): void {
  try {
    writeFileSync(boardBoundsFile(), JSON.stringify({ ...loadBoardBounds(), [boardId]: bounds }))
  } catch {
    // bounds are a convenience; never fail the close over them
  }
}

function openBoardWindow(boardId: string): void {
  const existing = boardWindows.get(boardId)
  if (existing && !existing.isDestroyed()) {
    existing.show()
    existing.focus()
    return
  }
  const saved = loadBoardBounds()[boardId]
  const win = new BrowserWindow({
    title: 'Board — Design Insaeit Agent',
    width: saved?.width ?? 960,
    height: saved?.height ?? 640,
    ...(saved ? { x: saved.x, y: saved.y } : {}),
    minWidth: 420,
    minHeight: 320,
    show: false,
    icon: appIcon,
    backgroundColor: nativeTheme.shouldUseDarkColors ? DARK_BG : '#ffffff',
    webPreferences: {
      preload: join(__dirname, '../preload/index.js'),
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: false,
      additionalArguments: ['--jaz-board-window'],
    },
  })
  boardWindows.set(boardId, win)
  connectionSession.attach(win)
  attachWindowLifecycle(win, { label: `board ${boardId}` })
  attachBrowserNavigationCommands(win)
  win.on('close', () => saveBoardBounds(boardId, win.getBounds()))
  win.on('closed', () => boardWindows.delete(boardId))
  if (process.env['ELECTRON_RENDERER_URL']) {
    win.loadURL(`${process.env['ELECTRON_RENDERER_URL']}/apps/${boardId}`)
  } else {
    win.loadFile(join(__dirname, '../renderer/index.html'), { hash: `/apps/${boardId}` })
  }
}

if (singleInstanceLock) {
  app.whenReady().then(() => {
  configureBrowserSessions(
    join(__dirname, '../preload/chrome.js'),
    join(__dirname, '../preload/passkeyFallback.js'),
    join(__dirname, '../preload/browserPasswordsFrame.js'),
  )
  installBrowserDownloads()
  installDroppedFileInspection()
  installFileActions(connectionSession)
  installClaudeConfigFiles(connectionSession)
  desktopApps = installDesktopApps({
    preloadPath: join(__dirname, '../preload/index.js'),
    rendererPath,
    appIcon,
    attachWindow: (win, label) => {
      connectionSession.attach(win)
      attachWindowLifecycle(win, { label })
      attachBrowserNavigationCommands(win)
    },
  })
  installApplicationMenu()
  registerDictation()

  // Renderer mirrors its theme choice here so the native chrome (macOS traffic
  // lights, native scrollbars) and any new window's paint color match.
  ipcMain.on('jaz:set-native-theme', trustedWindowListener((_event, source) => {
    if (source === 'light' || source === 'dark' || source === 'system') {
      nativeTheme.themeSource = source
    }
  }))

  ipcMain.on('jaz:set-window-buttons-visible', trustedWindowListener((event, visible) => {
    const window = BrowserWindow.fromWebContents(event.sender)
    if (process.platform === 'darwin' && window && typeof visible === 'boolean') {
      window.setWindowButtonVisibility(visible)
      // Hiding resets the native button frames. Electron still remembers the configured inset.
      if (visible) window.setWindowButtonPosition(window.getWindowButtonPosition())
    }
  }))

  installCredentialEncryption()
  ipcMain.handle('jaz:start-local-backend', (event) => {
    const record = connectionSession.authorizeOwner(event)
    if (!cloudConfig.localEnabled) {
      return Promise.resolve({ ok: false, error: 'Local backend is disabled for this build' })
    }
    const document = record.document
    return startLocalBackend().then((result) => {
      connectionSession.authorizeOwner(event, document)
      return result
    })
  })
  oidcGate.registerBegin(ipcMain, connectionSession.authorizeOwner, () => mainWindow)
  ipcMain.handle('jaz:pick-directory', async (event, defaultPath?: unknown) => {
    trustedWindow(event)
    const win = BrowserWindow.fromWebContents(event.sender)
    const options: Electron.OpenDialogOptions = {
      properties: ['openDirectory', 'createDirectory'],
      ...(typeof defaultPath === 'string' && isAbsolute(defaultPath) ? { defaultPath } : {}),
    }
    const result = win ? await dialog.showOpenDialog(win, options) : await dialog.showOpenDialog(options)
    return result.canceled ? null : (result.filePaths[0] ?? null)
  })
  ipcMain.handle('jaz:configure-notifications', (event, config) => {
    connectionSession.authorizeOwner(event)
    const active = connectionSession.current()
    if (config?.mode !== 'off' && (active.phase !== 'connected' || config?.baseUrl !== active.url || config?.token !== active.session?.token)) {
      return false
    }
    return notifications.configure(config)
  })
  ipcMain.handle('jaz:notifications:notch-access', (event) => {
    connectionSession.authorizeOwner(event)
    return notchAccess()
  })
  ipcMain.handle('jaz:notifications:share-focus', (event) => {
    connectionSession.authorizeOwner(event)
    return shareFocus()
  })
  updates.registerIpc()
  registerBackendIpc()

  ipcMain.on('jaz:open-board-window', trustedWindowListener((_event, boardId) => {
    if (typeof boardId === 'string' && boardId !== '') openBoardWindow(boardId)
  }))

  ipcMain.on('jaz:open-external-url', trustedWindowListener((_event, url) => {
    if (typeof url === 'string') openExternalURL(url)
  }))

  ipcMain.on('jaz:open-in-main', trustedWindowListener((_event, path, state?: OpenRouteState) => {
    if (typeof path === 'string' && path.startsWith('/')) openInMain(path, state?.startVoice === true ? { startVoice: true } : undefined)
  }))

  ipcMain.on('jaz:set-preview-url-target-active', trustedWindowListener((event, active) => {
    setPreviewURLTarget(event.sender, active === true)
  }))

  configureAppPermissions(session.defaultSession)
  configureLocalBackendTransport(session.defaultSession, LOCAL_BACKEND_URL)
  if (process.platform === 'darwin') {
    // Development runs inside Electron.app, so it borrows the Jaz icon. Packaged builds keep the bundle icon,
    // which follows the system icon style.
    if (!app.isPackaged) {
      app.dock?.setIcon(appIcon)
    }
    app.setAboutPanelOptions({
      applicationName: APP_NAME,
      applicationVersion: app.getVersion(),
    })
  }
  setupLauncher((window) => connectionSession.attach(window))
  // A macOS app launcher that had to start Jaz only needs it running, not on screen.
  createWindow(!process.argv.includes(SHIM_LAUNCH_ARG))
  const launchedApp = appLaunchArg(process.argv)
  if (launchedApp) desktopApps.launch(launchedApp)
  updates.start()
  app.on('activate', () => {
    if (!mainWindow || mainWindow.isDestroyed()) {
      createWindow()
      return
    }
    mainWindow.show()
    mainWindow.focus()
  })
  })
}

app.on('window-all-closed', () => {
  if (process.platform !== 'darwin') app.quit()
})

// Holding a quit cancels a logout, restart or shutdown, so then the backend is only told to stop.
let systemEnding = false
void app.whenReady().then(() => powerMonitor.on('shutdown', () => { systemEnding = true }))

let quit: 'idle' | 'stopping' | 'ready' = 'idle'
app.on('before-quit', (event) => {
  if (quit === 'ready') return
  // Hold the quit until the backend has had its drain time and really exited.
  if (!systemEnding) event.preventDefault()
  if (quit === 'stopping') return
  quit = 'stopping'
  oidcGate.clear()
  notifications.stop()
  assistant.teardown()
  desktopApps?.teardown()
  // A second instance quits before 'ready', when globalShortcut throws.
  if (app.isReady()) teardownLauncher()
  void terminateLocalBackend({ timeoutMs: 20_000, forceTimeoutMs: 1_000 }, 'before_quit').finally(() => {
    quit = 'ready'
    if (!systemEnding) app.quit()
  })
})
