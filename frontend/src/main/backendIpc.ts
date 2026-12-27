import { mkdirSync } from 'node:fs'
import { BrowserWindow, ipcMain, shell } from 'electron'
import { getBackendStatus, onBackendStatus } from './backend'
import { logsDir } from './diagnostics'
import { trustedWindow } from './permissions'

export function registerBackendIpc(): void {
  onBackendStatus((status) => {
    for (const win of BrowserWindow.getAllWindows()) win.webContents.send('jaz:backend-status', status)
  })
  ipcMain.handle('jaz:get-backend-status', (event) => {
    trustedWindow(event)
    return getBackendStatus()
  })
  ipcMain.handle('jaz:open-logs', async (event) => {
    trustedWindow(event)
    mkdirSync(logsDir(), { recursive: true })
    await shell.openPath(logsDir())
  })
}
