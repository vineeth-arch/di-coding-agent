import type { Session } from '@/lib/api/types'

export type ThreadModelBaseline = {
  agent: string
  model_provider?: string
  model?: string
  reasoning_effort?: string
}

export function normalizeModelProvider(agent: string, provider?: string): string {
  const trimmed = provider?.trim() ?? ''
  if (!trimmed || trimmed.toLowerCase() === agent.trim().toLowerCase()) return ''
  return trimmed
}

export function threadModelSelectionChanged(
  baseline: ThreadModelBaseline,
  selected: { agent: string; provider: string; model: string; effort: string },
): boolean {
  const baselineProvider = normalizeModelProvider(baseline.agent, baseline.model_provider)
  return (
    selected.agent !== baseline.agent ||
    selected.provider !== baselineProvider ||
    selected.model !== (baseline.model ?? '') ||
    selected.effort !== (baseline.reasoning_effort ?? '')
  )
}

export function pendingThreadModelApplied(saved: Session | null, session: Session): boolean {
  if (!saved?.next_model || session.next_model) return false
  const current = session.runtime_ref?.agent?.trim() ?? ''
  return (
    current === saved.next_model.agent &&
    (session.model ?? '') === (saved.next_model.model ?? '') &&
    normalizeModelProvider(current, session.model_provider) ===
      normalizeModelProvider(saved.next_model.agent, saved.next_model.model_provider) &&
    (session.reasoning_effort ?? '') === (saved.next_model.reasoning_effort ?? '')
  )
}
