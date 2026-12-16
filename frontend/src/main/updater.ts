import { type BrowserWindow, ipcMain } from 'electron'
import type { UpdateStatus } from '../shared/update'
import { trustedWindow } from './permissions'

type InstallUpdateResult = {
  ok: boolean
  error?: string
}

const DISABLED_MESSAGE =
  'Automatic upstream Jaz updates are disabled in Design Insaeit Agent. Use scripts/upstream-sync.sh to review upstream releases safely.'

export function createUpdateController(getMainWindow: () => BrowserWindow | null) {
  let status: UpdateStatus = { state: 'idle' }

  function setStatus(next: UpdateStatus): void {
    status = next
    getMainWindow()?.webContents.send('jaz:update-status', next)
  }

  function check(manual = false): void {
    if (manual) {
      setStatus({ state: 'error', message: DISABLED_MESSAGE })
    }
  }

  function install(): InstallUpdateResult {
    return { ok: false, error: DISABLED_MESSAGE }
  }

  return {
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
      // Upstream auto-updater intentionally disabled to prevent overwriting Design Insaeit Agent with Jaz releases.
    },
  }
}
