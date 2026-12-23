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

export type ModelPreflight = {
  ok: boolean
  reason?: string
  fix?: string
  provider?: string
  reachable: boolean
}

export const LOCAL_MODEL_PROVIDERS = ['ollama', 'lmstudio', 'mlx']

export function isLocalModelProvider(provider: string): boolean {
  return LOCAL_MODEL_PROVIDERS.includes(provider.trim().toLowerCase())
}

// Older backends have no preflight endpoint; a 404 means "nothing to check".
export function preflightFromError(status: number | undefined): ModelPreflight | null {
  return status === 404 ? { ok: true, reachable: true } : null
}

export type PreflightState = 'idle' | 'checking' | 'ready' | 'blocked'

export function preflightState(checking: boolean, result: ModelPreflight | null | undefined): PreflightState {
  if (checking) return 'checking'
  if (!result) return 'idle'
  return result.ok ? 'ready' : 'blocked'
}

export function canConfirmModelChange(input: {
  changed: boolean
  preflight: ModelPreflight | null | undefined
  checking: boolean
  inFlight: boolean
  selectionReady: boolean
}): boolean {
  return Boolean(
    input.changed && input.selectionReady && !input.inFlight && !input.checking && input.preflight?.ok,
  )
}

export type ModelChangeResult =
  | { kind: 'applied'; model: string }
  | { kind: 'queued'; model: string; previousModel: string }
  | { kind: 'error'; message: string }

// A response carrying next_model means the change is pending (thread was busy).
export function modelChangeResult(
  response: Session | null | undefined,
  error: { message?: string } | null | undefined,
  previous: { model?: string; agent: string },
): ModelChangeResult {
  if (error || !response) return { kind: 'error', message: error?.message || 'The model could not be changed.' }
  if (response.next_model) {
    return {
      kind: 'queued',
      model: response.next_model.model || response.next_model.agent,
      previousModel: previous.model || previous.agent,
    }
  }
  return { kind: 'applied', model: response.model || response.runtime_ref?.agent || previous.agent }
}

// Posting the thread's current selection clears a pending change.
export function cancelPendingPayload(session: Session): {
  agent: string
  model: string
  model_provider?: string
  reasoning_effort?: string
} {
  return {
    agent: session.runtime_ref?.agent?.trim() ?? '',
    model: session.model ?? '',
    model_provider: session.model_provider,
    reasoning_effort: session.reasoning_effort,
  }
}
