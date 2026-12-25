const inrFormat = new Intl.NumberFormat('en-IN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })

// ₹ with Indian digit grouping (1,23,456.00). Unknown amounts render as an em dash.
export function formatINR(value: number | null | undefined): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return '—'
  return `₹${inrFormat.format(value)}`
}

export function errorMessage(err: unknown): string {
  return err instanceof Error ? err.message : String(err)
}

export function isConflict(err: unknown): boolean {
  return typeof err === 'object' && err !== null && (err as { status?: number }).status === 409
}

// "estimate" / "reported" label for a cost; partial totals are flagged as lower bounds.
export function costLabel(cost: { known: boolean; label?: string; partial?: boolean }): string {
  if (!cost.known) return 'unpriced'
  const base = cost.label === 'reported' ? 'reported' : 'estimate'
  return cost.partial ? `${base}, partial` : base
}

export const ALERT_STATES = ['none', 'ok', 'warn', 'exceeded', 'unknown'] as const

export function alertTone(state: string): string {
  switch (state) {
    case 'exceeded': return 'bg-danger-soft text-danger'
    case 'warn': return 'bg-surface-2 text-ink'
    default: return 'bg-surface-2 text-ink-2'
  }
}

// Parses a limit input: blank is "unset" (null), otherwise a finite number >= 0.
export function parseLimit(raw: string): number | null | 'invalid' {
  const t = raw.trim()
  if (t === '') return null
  const n = Number(t)
  return Number.isFinite(n) && n >= 0 ? n : 'invalid'
}

export function healthSummary(r: { ok: boolean; latency_ms: number; error_class?: string; error?: string }): string {
  if (r.ok) return `healthy, ${r.latency_ms} ms`
  return `${r.error_class || 'failed'}${r.error ? `: ${r.error}` : ''}, ${r.latency_ms} ms`
}

export function suiteCounts(s: { passed: number; failed: number; skipped: number }): string {
  return `${s.passed} passed, ${s.failed} failed, ${s.skipped} skipped`
}
