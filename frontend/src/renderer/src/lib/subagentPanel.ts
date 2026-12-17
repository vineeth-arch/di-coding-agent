import type { ProviderSubagentView } from '@/lib/providerSubagents'
import { subagentRunning } from '@/lib/providerSubagents'

export type SubagentGroups = { running: ProviderSubagentView[]; finished: ProviderSubagentView[] }

export function groupSubagents(subagents: ProviderSubagentView[]): SubagentGroups {
  const running: ProviderSubagentView[] = []
  const finished: ProviderSubagentView[] = []
  for (const subagent of subagents) (subagentRunning(subagent) ? running : finished).push(subagent)
  return { running, finished }
}

export function totalSteps(subagents: ProviderSubagentView[]): number {
  return subagents.reduce((sum, subagent) => sum + (subagent.steps ?? 0), 0)
}

export function maxSteps(subagents: ProviderSubagentView[]): number {
  return subagents.reduce((max, subagent) => Math.max(max, subagent.steps ?? 0), 0)
}

export function progressFraction(steps: number | undefined, max: number): number {
  if (!steps || max <= 0) return 0
  return Math.min(1, steps / max)
}

export function formatElapsed(ms: number): string {
  const total = Math.max(0, Math.floor(ms / 1000))
  const h = Math.floor(total / 3600)
  const m = Math.floor((total % 3600) / 60)
  const s = total % 60
  const ss = String(s).padStart(2, '0')
  return h ? `${h}:${String(m).padStart(2, '0')}:${ss}` : `${m}:${ss}`
}

// Wall clock of the whole group: earliest start to now while any runs, else to
// the latest completion. Null when nothing has a start time.
export function wallClockMs(subagents: ProviderSubagentView[], now: number): number | null {
  const starts = subagents.map((s) => s.started_at_ms).filter((v): v is number => typeof v === 'number' && v > 0)
  if (!starts.length) return null
  const start = Math.min(...starts)
  if (subagents.some(subagentRunning)) return Math.max(0, now - start)
  const ends = subagents.map((s) => s.completed_at_ms).filter((v): v is number => typeof v === 'number' && v > 0)
  if (!ends.length) return null
  return Math.max(0, Math.max(...ends) - start)
}

export function subagentElapsedMs(subagent: ProviderSubagentView, now: number): number | null {
  const start = subagent.started_at_ms
  if (!start) return null
  const end = subagentRunning(subagent) ? now : subagent.completed_at_ms
  return end ? Math.max(0, end - start) : null
}

function hash(id: string): number {
  let h = 2166136261
  for (let i = 0; i < id.length; i++) {
    h ^= id.charCodeAt(i)
    h = Math.imul(h, 16777619)
  }
  return h >>> 0
}

// Deterministic 5x5 mirrored pixel pattern: 15 bits fill columns 0-2, mirrored to 3-4.
export function avatarPixels(id: string): boolean[][] {
  let bits = hash(id)
  const rows: boolean[][] = []
  for (let y = 0; y < 5; y++) {
    const half = [0, 1, 2].map(() => {
      const on = (bits & 1) === 1
      bits = (bits >>> 1) | ((bits & 1) << 31)
      return on
    })
    rows.push([half[0], half[1], half[2], half[1], half[0]])
  }
  if (!rows.some((row) => row.some(Boolean))) rows[2][2] = true
  return rows
}

export function avatarColor(id: string): string {
  return `hsl(${hash(`${id}#hue`) % 360} 55% 55%)`
}

export function stepsOmitted(subagent: ProviderSubagentView): number {
  return Math.max(0, (subagent.steps ?? 0) - (subagent.recent_steps?.length ?? 0))
}
