import { useQuery, useQueryClient } from '@tanstack/react-query'
import { RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { fetchDIQuota } from '@/lib/api/dicoding'

const AVAILABILITY: Record<string, string> = {
  available: 'Up to date',
  stale: 'Out of date',
  unknown: 'Unknown',
  error: "Couldn't read",
}

const PROVENANCE: Record<string, string> = {
  local_counted: ' • counted on this computer',
  cost_estimate: ' • cost estimate',
}

export function PlanLimits() {
  const qc = useQueryClient()
  const [forceRefresh, setForceRefresh] = useState(false)
  const quotaQ = useQuery({
    queryKey: ['di-quota', forceRefresh],
    queryFn: () => fetchDIQuota(forceRefresh),
  })
  const snap = quotaQ.data

  return (
  <section className="rounded-xl border border-border bg-panel p-4">
    <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
      <div>
        <h2 className="text-[14px] font-semibold">Plan limits (CodexBar)</h2>
        <p className="text-[12px] text-ink-2">
          {snap?.codexbar_available
            ? `Connected to ${snap.codexbar_version || 'CodexBar CLI'}`
            : 'CodexBar unavailable — reporting Unknown without fabricating figures'}
        </p>
      </div>
      <Button
        size="sm"
        variant="soft"
        onClick={() => {
          setForceRefresh(true)
          qc.invalidateQueries({ queryKey: ['di-quota'] })
        }}
      >
        <RefreshCw size={13} />
        Refresh Quotas
      </Button>
    </div>

    <div className="grid gap-3 md:grid-cols-2">
      {(snap?.providers ?? []).map((q) => (
        <div key={q.provider} className="rounded-lg border border-border bg-bg p-3 text-[12px]">
          <div className="flex items-center justify-between">
            <span className="font-semibold capitalize">{q.provider}</span>
            <span className="rounded-full bg-surface-2 px-2 py-0.5 text-[11px] text-ink-2">
              {AVAILABILITY[q.availability] ?? q.availability}
              {PROVENANCE[q.provenance]}
            </span>
          </div>
          {q.account_identity && (
            <p className="mt-1 text-ink-2">
              {q.account_identity} {q.plan ? `(${q.plan})` : ''}
            </p>
          )}
          <div className="mt-2 grid grid-cols-2 gap-2">
            <div className="rounded-md bg-panel p-2">
              <div className="text-[11px] text-ink-3">Session</div>
              <div className="text-[13px] font-medium">
                {q.session?.remaining_percent !== undefined
                  ? `${q.session.remaining_percent.toFixed(0)}% left`
                  : 'Unknown'}
              </div>
              {q.session?.reset_countdown && (
                <div className="text-[11px] text-ink-2">Resets in {q.session.reset_countdown}</div>
              )}
            </div>
            <div className="rounded-md bg-panel p-2">
              <div className="text-[11px] text-ink-3">Weekly</div>
              <div className="text-[13px] font-medium">
                {q.weekly?.remaining_percent !== undefined
                  ? `${q.weekly.remaining_percent.toFixed(0)}% left`
                  : 'Unknown'}
              </div>
              {q.weekly?.reset_countdown && (
                <div className="text-[11px] text-ink-2">Resets in {q.weekly.reset_countdown}</div>
              )}
            </div>
          </div>
          {q.forecast?.summary && (
            <p className="mt-2 text-[11px] text-ink-2">{q.forecast.summary}</p>
          )}
          {q.local_tokens && (
            <p className="mt-1 text-[11px] text-ink-3">
              Local counted (7d): {q.local_tokens.input_tokens} in / {q.local_tokens.output_tokens} out
            </p>
          )}
        </div>
      ))}
    </div>
  </section>
  )
}
