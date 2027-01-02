import { execFileSync } from 'node:child_process'

export type ProcessIdentity = { command: string; startedAt: string }

// What ps reports for a live process. Null when it is gone, or on Windows where nothing can be verified.
export function processIdentity(pid: number): ProcessIdentity | null {
  if (process.platform === 'win32') return null
  try {
    const out = execFileSync('/bin/ps', ['-ww', '-p', String(pid), '-o', 'lstart=,comm='], {
      encoding: 'utf8',
      env: { LC_ALL: 'C', TZ: 'UTC' },
      timeout: 3_000,
    })
    const match = out.trim().match(/^(\S+\s+\S+\s+\d+\s+[\d:]+\s+\d{4})\s+(.+)$/)
    return match ? { startedAt: match[1], command: match[2] } : null
  } catch {
    return null
  }
}
