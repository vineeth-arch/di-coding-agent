// Dev builds get their own port so they never adopt or stop the installed app's backend.
export const LOCAL_BACKEND_URL = import.meta.env.DEV ? 'http://127.0.0.1:5398' : 'http://127.0.0.1:5399'
export const LOCAL_BACKEND_SCHEME = 'dicoding-local'
export const LOCAL_BACKEND_TRANSPORT_URL = `${LOCAL_BACKEND_SCHEME}://backend`
export const MCP_WIDGET_SCHEME = 'dicoding-widget'
