import { get, post, put } from '@/lib/api/client'

export type ScriptCommand = {
  id: string
  name: string
  source: string
  command: string
  // What an approval covers.
  text: string
  approved: boolean
}

export type ScriptRun = {
  id: string
  folder: string
  command: string
  started_at: string
  status: 'running' | 'exited' | 'failed' | 'stopped'
  exit_code?: number
  addresses?: string[]
  tail?: string
}

export type SavedCommands = { setup?: string; dev?: Record<string, string> }

export type ProjectScripts = {
  folder: string
  saved: SavedCommands
  commands: ScriptCommand[]
  runs: ScriptRun[]
  warnings?: string[]
}

export function projectScriptsApi(sessionId: string) {
  const base = `/v1/di/project-scripts/${encodeURIComponent(sessionId)}`
  return {
    overview: () => get<ProjectScripts>(base),
    save: (saved: SavedCommands) => put<void>(base, saved),
    approve: (id: string, text: string) => post<void>(`${base}/approve`, { id, text }),
    start: (id: string) => post<ScriptRun>(`${base}/start`, { id }),
    stop: (id: string) => post<void>(`${base}/stop`, { id }),
    output: (id: string) => get<{ output: string }>(`${base}/output?id=${encodeURIComponent(id)}`),
  }
}
