import '@fontsource-variable/inter'
import '@fontsource-variable/jetbrains-mono'
import '@fontsource/instrument-serif/400-italic.css'
import '@xterm/xterm/css/xterm.css'
import './styles/globals.css'

// Side-effect import: applies saved appearance prefs (effects, zoom, fonts) to
// the document root at startup, keeping it aligned with the pre-paint script.
import './lib/appearance'
import { createRoot } from 'react-dom/client'
import { reloadOnce } from './components/status/chunkReload'
import { ErrorNotice } from './components/status/ErrorScreen'
import { clientRuntime } from './lib/clientRuntime'
import { publicShareToken } from './lib/publicShare'

// A public link is a page of its own. It loads none of the workspace, so
// opening one never connects, signs in or counts as opening the app.
const token = clientRuntime.kind === 'web' ? publicShareToken(window.location.pathname) : null
// A chunk goes missing when the app was updated under an open window.
window.addEventListener('vite:preloadError', reloadOnce)
const loading = token === null
  ? import('./workspace')
  : import('./share').then(({ mountPublicShare }) => mountPublicShare(token))
void loading.catch((error: unknown) => {
  if (!reloadOnce()) createRoot(document.getElementById('root')!).render(<ErrorNotice level="app" error={error} />)
})
