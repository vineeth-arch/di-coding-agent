import { readFileSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { app, BrowserWindow, ipcMain, systemPreferences } from 'electron'
import { trustedWindow } from './permissions'

const HOLD_MS = 1_000
const HINT_MS = 1_500
const HINT_HTML =
  '<meta charset="utf-8"><body style="margin:0;height:100vh;display:grid;place-items:center;border-radius:12px;background:#222e;color:#fff;font:15px system-ui">Hold ⌘Q to quit</body>'

function showHintWindow(): BrowserWindow {
  const win = new BrowserWindow({
    width: 220,
    height: 56,
    show: false,
    frame: false,
    transparent: true,
    focusable: false,
    skipTaskbar: true,
    alwaysOnTop: true,
    type: 'panel',
  })
  win.setIgnoreMouseEvents(true)
  win.setVisibleOnAllWorkspaces(true, { visibleOnFullScreen: true, skipTransformProcessType: true })
  win.once('ready-to-show', () => win.showInactive())
  void win.loadURL(`data:text/html,${encodeURIComponent(HINT_HTML)}`)
  return win
}

// macOS reports a held ⌘Q only as repeated shortcut activations, at the user's key repeat rate.
// Returns the handler for the Quit menu item; only its keyboard shortcut needs holding.
export function installHoldToQuit(): (viaShortcut: boolean) => void {
  const file = join(app.getPath('userData'), 'hold-to-quit.json')
  let enabled = true
  try {
    enabled = JSON.parse(readFileSync(file, 'utf8')) !== false
  } catch {
    // never set
  }
  ipcMain.handle('jaz:hold-to-quit', (event, value?: unknown) => {
    trustedWindow(event)
    if (typeof value === 'boolean') {
      enabled = value
      writeFileSync(file, JSON.stringify(value))
    }
    return enabled
  })

  let start = 0
  let last = 0
  let presses = 0
  let hint: BrowserWindow | null = null
  let hideHint: NodeJS.Timeout | undefined
  const dismiss = () => {
    clearTimeout(hideHint)
    if (hint && !hint.isDestroyed()) hint.destroy()
    hint = null
  }

  return (viaShortcut) => {
    // Both settings count in 15 ms steps and read 0 when never changed; a huge value means repeat is off.
    const steps = Math.max(
      systemPreferences.getUserDefault('InitialKeyRepeat', 'integer') || 68,
      systemPreferences.getUserDefault('KeyRepeat', 'integer'),
    )
    if (!viaShortcut || !enabled || steps > 200) {
      app.quit()
      return
    }
    const now = Date.now()
    if (now - last > steps * 15 + 200) {
      start = now
      presses = 0
    }
    last = now
    presses += 1
    // Three activations, so that a double tap is never taken for a hold.
    if (presses > 2 && now - start >= HOLD_MS) {
      dismiss()
      app.quit()
      return
    }
    clearTimeout(hideHint)
    hint ??= showHintWindow()
    hideHint = setTimeout(dismiss, HINT_MS)
  }
}
