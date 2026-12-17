import { useQuery } from '@tanstack/react-query'
import type { PlanEntry } from '@/lib/api/canonicalThreadTypes'
import { type SessionActivity, sessionActivityQuery } from '@/lib/api/sessions'

// How far a run is through its own plan (TodoWrite, plan tool or ACP plan).
export type PlanProgress = { done: number; total: number; current?: string }

const finished = (status?: string) => /^(completed|done)$/i.test(status ?? '')

// The newest plan of a thread's activity; `current` is its first open step.
export function planProgress(activity?: Pick<SessionActivity, 'plans'>): PlanProgress | null {
  const plan = activity?.plans?.[0]
  if (!plan?.total) return null
  const current = /^\s*- \[ \] (.+)$/m.exec(plan.markdown)?.[1]?.trim()
  return { done: plan.done, total: plan.total, current }
}

// A subagent's plan entries; the step in progress wins over the first open one.
export function entriesProgress(entries?: PlanEntry[]): PlanProgress | null {
  if (!entries?.length) return null
  const open = entries.filter((e) => !finished(e.status))
  const current = (open.find((e) => /in_progress/i.test(e.status ?? '')) ?? open[0])?.content
  return { done: entries.length - open.length, total: entries.length, current }
}

export const progressTitle = (p: PlanProgress) => `${p.done}/${p.total}${p.current ? ` · ${p.current}` : ''}`

// Only running threads poll, so the sidebar's cost stays with what moves.
export function useThreadProgress(id: string, running: boolean): PlanProgress | null {
  const { data } = useQuery({
    ...sessionActivityQuery(id),
    enabled: running,
    refetchInterval: running ? 8000 : false,
    select: planProgress,
  })
  return running ? (data ?? null) : null
}
