/** What the desktop shell knows about its own backend, sent to every window. */
export interface BackendStatus {
  state: 'starting' | 'ready' | 'restarting' | 'stopped' | 'failed'
  /** Plain-language cause, already redacted. Set for restarting and failed. */
  reason?: string
  /** 1-based restart attempt while restarting. */
  attempt?: number
  /** Epoch milliseconds of the next automatic attempt. */
  nextRetryAt?: number
  /** Absolute path of the backend log. */
  logPath?: string
}
