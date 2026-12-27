import { contextPercent, modeLabel } from './toolPresentation'

// Composer-footer meter: percent of the context window in use plus the
// permission-mode pill. Pure props so the owner decides where the numbers
// come from (session.usage.context_tokens, useContextWindow, current mode id).
export function ContextMeter({
  contextTokens,
  contextWindow,
  modeId,
}: {
  contextTokens?: number
  contextWindow?: number | null
  modeId?: string
}) {
  const pct = contextPercent(contextTokens, contextWindow)
  const mode = modeLabel(modeId)
  if (pct === null && !mode) return null
  const tone = pct !== null && pct >= 90 ? 'bg-destructive' : pct !== null && pct >= 75 ? 'bg-running' : 'bg-ink-3'
  return (
    <div className="flex items-center gap-2 text-[11px] text-ink-3">
      {mode ? <span className="rounded-md bg-list-hover px-1.5 py-0.5 font-medium text-ink-2">{mode}</span> : null}
      {pct !== null ? (
        <span
          className="flex items-center gap-1.5 tabular-nums"
          title={`${pct}% of context window used`}
        >
          <span className="h-1 w-10 overflow-hidden rounded-full bg-border/70" role="progressbar" aria-label="Context window used" aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct}>
            <span className={`block h-full rounded-full transition-[width] duration-300 ${tone}`} style={{ width: `${pct}%` }} />
          </span>
          {pct}%
        </span>
      ) : null}
    </div>
  )
}
