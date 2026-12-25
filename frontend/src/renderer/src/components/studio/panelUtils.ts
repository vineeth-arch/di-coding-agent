const inrFormat = new Intl.NumberFormat('en-IN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })

// ₹ with Indian digit grouping (1,23,456.00). Unknown amounts render as "unknown".
export function formatINR(value: number | null | undefined): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return 'unknown'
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

// Parses a limit input: blank is "unset" (null), otherwise rupees with at most 2 decimals.
export function parseLimit(raw: string): number | null | 'invalid' {
  const t = raw.trim()
  if (t === '') return null
  return /^\d+(\.\d{1,2})?$/.test(t) ? Number(t) : 'invalid'
}

// Merge semantics: untouched fields (null) are omitted, blank saves 0, junk is an error.
export function buildLimitsPatch(
  daily: string | null,
  monthly: string | null,
): { body: { daily_inr?: number; monthly_inr?: number } } | { error: string } {
  const body: { daily_inr?: number; monthly_inr?: number } = {}
  for (const [key, raw] of [['daily_inr', daily], ['monthly_inr', monthly]] as const) {
    if (raw === null) continue
    const v = parseLimit(raw)
    if (v === 'invalid') return { error: 'Limits must be rupees with up to 2 decimals, 0 or more.' }
    body[key] = v ?? 0
  }
  if (Object.keys(body).length === 0) return { error: 'Change a limit before saving.' }
  return { body }
}

// Amount text for an alert: partial spend is a lower bound, unknown state hides the amount.
export function alertAmount(a: { state: string; partial?: boolean; spent_inr: number }): string {
  if (a.state === 'unknown') return 'unknown'
  return `${a.partial ? '≥' : ''}${formatINR(a.spent_inr)}`
}

const SERVER_CODES: Record<string, string> = {
  unknown_suite: 'Unknown QA suite. Valid suites: go, vitest, playwright.',
  no_matching_suite: 'None of the requested QA suites were found in this project.',
  qa_run_in_progress: 'A QA run is already in progress for this project.',
  project_not_found: 'This project could not be found.',
  projects_unavailable: 'Projects are unavailable right now.',
  registry_unavailable: 'The MCP registry is unavailable right now. Try again later.',
  registry_schema_mismatch: 'The MCP registry returned data this app does not understand.',
  mcp_store_unavailable: 'The MCP server store is unavailable right now.',
  mcp_server_not_found: 'That MCP server is no longer installed.',
  decisions_unavailable: 'Decisions are unavailable right now.',
}

// Friendly text for backend error codes; unknown messages pass through.
export function friendlyError(err: unknown): string {
  const msg = errorMessage(err)
  return SERVER_CODES[msg] ?? msg
}

export function isNoFolder(err: unknown): boolean {
  return errorMessage(err) === 'project_has_no_folder'
}

export type TokenKey = { file: string; line: number; name: string; value: string; selector: string }

// Request body for a token edit, built from the snapshot taken when Edit was clicked.
export function tokenUpdateBody(snapshot: TokenKey, newValue: string) {
  return { file: snapshot.file, name: snapshot.name, selector: snapshot.selector, line: snapshot.line, oldValue: snapshot.value, newValue }
}

// What the UI does after a failed token save.
export function tokenSaveOutcome(err: unknown): { reload: boolean; notice: string | null } {
  return isConflict(err)
    ? { reload: true, notice: 'That value changed on disk since it was loaded. The table has been reloaded; try again.' }
    : { reload: false, notice: null }
}

// Clears a selected project id that is no longer in the list.
export function validProjectId(id: string, projects: Array<{ id: string }> | undefined): string {
  return projects && !projects.some((p) => p.id === id) ? '' : id
}

export function healthSummary(r: { ok: boolean; latency_ms: number; error_class?: string; error?: string }): string {
  if (r.ok) return `healthy, ${r.latency_ms} ms`
  return `${r.error_class || 'failed'}${r.error ? `: ${r.error}` : ''}, ${r.latency_ms} ms`
}

export function suiteCounts(s: { passed: number; failed: number; skipped: number }): string {
  return `${s.passed} passed, ${s.failed} failed, ${s.skipped} skipped`
}

// True when any suite in the last QA run failed or errored.
export function hasQAFailures(r: { suites: Array<{ status: string; failed: number }> } | undefined): boolean {
  return !!r?.suites.some((s) => s.failed > 0 || /fail|error/i.test(s.status))
}

export const REPO_RE = /^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/
export function validRepo(repo: string): boolean {
  return REPO_RE.test(repo.trim())
}

// Positive integer from a text field, else null.
export function parseNumber(raw: string): number | null {
  const t = raw.trim().replace(/^#/, '')
  return /^\d+$/.test(t) && Number(t) > 0 ? Number(t) : null
}

const GH_STATUS_TEXT: Record<number, string> = {
  401: 'Not signed in to GitHub. Run `gh auth login` in Terminal, then try again.',
  404: 'Not found.',
  409: 'Conflict.',
  415: 'The request was not accepted.',
}

// Readable GitHub error: status-specific lead-in plus the server's own message.
export function githubError(err: unknown): string {
  const status = typeof err === 'object' && err !== null ? (err as { status?: number }).status : undefined
  const msg = friendlyError(err)
  const lead = status ? GH_STATUS_TEXT[status] : undefined
  if (!lead) return msg
  return status === 401 || msg === lead ? lead : `${lead} ${msg}`
}

// Only http(s) URLs may become links; anything else (javascript:, file:, junk) is plain text.
export function safeHttpUrl(href: string | undefined | null): string | null {
  if (!href) return null
  try {
    const u = new URL(href)
    return u.protocol === 'https:' || u.protocol === 'http:' ? href : null
  } catch {
    return null
  }
}
