import { app, type BrowserWindow, ipcMain, powerMonitor } from 'electron'
import { autoUpdater } from './forkUpdater'
import type { UpdateStatus } from '../shared/update'
import { terminateLocalBackend } from './backend'
import { trustedWindow } from './permissions'

const UPDATE_CHECK_INTERVAL_MS = 5 * 60 * 1000

type InstallUpdateResult = {
  ok: boolean
  error?: string
}

function updateVersion(info: { version?: string }): string | undefined {
  return typeof info.version === 'string' && info.version !== '' ? info.version : undefined
}

export function createUpdateController(getMainWindow: () => BrowserWindow | null) {
  let timer: NodeJS.Timeout | null = null
  let status: UpdateStatus = { state: 'idle' }
  let manualCheck = false
  let windowLoaded = false
  let backendHealthy = false
  let confirmed = false

  // After an update the previous bundle is a rollback target; release it only once the new version is usable.
  function confirmIfHealthy(): void {
    if (confirmed || !windowLoaded || !backendHealthy) return
    confirmed = true
    void autoUpdater.confirmHealthy().catch((err: unknown) => console.error('Design Insaeit Agent update cleanup failed', err))
  }

  function currentVersion(): string | undefined {
    return 'version' in status ? status.version : undefined
  }

  function setStatus(next: UpdateStatus): void {
    status = next
    getMainWindow()?.webContents.send('jaz:update-status', next)
  }

  function downloadStatus(next: UpdateStatus): void {
    if (status.state !== 'installing') setStatus(next)
  }

  function check(manual = false): void {
    if (!app.isPackaged) {
      if (manual) setStatus({ state: 'error', message: 'Update checks require a packaged app.' })
      return
    }
    if (
      status.state === 'checking' ||
      status.state === 'available' ||
      status.state === 'downloading' ||
      status.state === 'downloaded' ||
      status.state === 'installing'
    ) {
      return
    }
    manualCheck = manual
    if (manual) setStatus({ state: 'checking' })
    void autoUpdater.checkForUpdates().catch((err: unknown) => {
      console.error('Design Insaeit Agent update check failed', err)
      const wasManual = manualCheck
      manualCheck = false
      if (wasManual || status.state === 'checking') {
        downloadStatus({ state: 'error', message: err instanceof Error ? err.message : String(err) })
      }
    })
  }

  function fail(message: string): void {
    if (status.state === 'installing' || status.state === 'downloaded') {
      setStatus({ state: 'downloaded', version: status.version, error: message })
    } else {
      setStatus({ state: 'error', message })
    }
  }

  async function installDownloaded(installing: UpdateStatus): Promise<void> {
    try {
      await terminateLocalBackend({ timeoutMs: 20_000, forceTimeoutMs: 1_000 }, 'install_update')
      if (status !== installing) return
      autoUpdater.quitAndInstall()
    } catch (err) {
      if (status === installing) fail(err instanceof Error ? err.message : String(err))
    }
  }

  function install(): InstallUpdateResult {
    if (status.state === 'installing') return { ok: true }
    if (status.state !== 'downloaded') return { ok: false, error: 'update is not ready' }
    const installing: UpdateStatus = { state: 'installing', version: status.version }
    setStatus(installing)
    void installDownloaded(installing)
    return { ok: true }
  }

  return {
    markWindowLoaded(): void {
      windowLoaded = true
      confirmIfHealthy()
    },

    markBackendHealthy(): void {
      backendHealthy = true
      confirmIfHealthy()
    },

    sendStatusTo(win: BrowserWindow): void {
      if (status.state !== 'idle') win.webContents.send('jaz:update-status', status)
    },

    checkForUpdates(): void {
      check(true)
    },

    registerIpc(): void {
      ipcMain.handle('jaz:get-update-status', (event) => {
        trustedWindow(event)
        return status
      })
      ipcMain.handle('jaz:install-update', (event) => {
        trustedWindow(event)
        return install()
      })
    },

    start(): void {
      if (!app.isPackaged || timer) return
      autoUpdater.autoDownload = true
      autoUpdater.autoInstallOnAppQuit = false
      autoUpdater.on('update-available', (info) => {
        manualCheck = false
        downloadStatus({ state: 'available', version: updateVersion(info) })
      })
      autoUpdater.on('download-progress', (info) => {
        const percent = Number.isFinite(info.percent) ? Math.max(0, Math.min(100, info.percent)) : 0
        downloadStatus({ state: 'downloading', percent, version: currentVersion() })
      })
      autoUpdater.on('update-downloaded', (info) =>
        downloadStatus({ state: 'downloaded', version: updateVersion(info) }),
      )
      autoUpdater.on('update-not-available', () => {
        const wasManual = manualCheck
        manualCheck = false
        downloadStatus(wasManual ? { state: 'up-to-date', version: app.getVersion() } : { state: 'idle' })
      })
      autoUpdater.on('error', (err) => {
        console.error('Design Insaeit Agent updater error', err)
        if (status.state !== 'idle') {
          fail(err instanceof Error ? err.message : String(err))
        }
      })
      setTimeout(check, 10_000).unref()
      timer = setInterval(check, UPDATE_CHECK_INTERVAL_MS)
      timer.unref()
      powerMonitor.on('resume', () => check())
    },
  }
}
