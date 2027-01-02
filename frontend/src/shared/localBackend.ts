declare const __DEV_BACKEND__: boolean | undefined

// Dev builds get their own port so they never adopt or stop the installed app's
// backend. vite.cloud.ts defines the flag; code bundled without it uses 5399.
export const LOCAL_BACKEND_URL =
  typeof __DEV_BACKEND__ !== 'undefined' && __DEV_BACKEND__ ? 'http://127.0.0.1:5398' : 'http://127.0.0.1:5399'
export const LOCAL_BACKEND_SCHEME = 'dicoding-local'
export const LOCAL_BACKEND_TRANSPORT_URL = `${LOCAL_BACKEND_SCHEME}://backend`
export const MCP_WIDGET_SCHEME = 'dicoding-widget'
