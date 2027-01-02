import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import {
  fetchSpendAlerts,
  fetchSpendCost,
  fetchSpendLimits,
  saveSpendLimits,
  type SpendAlert,
  type SpendRange,
} from '@/lib/api/dicoding'
import { EnableSpendAlerts } from './SpendAlertWatcher'
import { alertAmount, alertTone, buildLimitsPatch, costLabel, errorMessage, formatINR } from './panelUtils'

const RANGES: Array<{ id: SpendRange; label: string }> = [
  { id: 'today', label: 'Today' },
  { id: '7d', label: '7 days' },
  { id: '30d', label: '30 days' },
]
const rateFormat = new Intl.NumberFormat('en-IN', { maximumFractionDigits: 4 })
const INPUT = 'w-36 rounded-lg border border-border bg-bg px-3 py-2 text-[13px] text-ink focus-visible:outline focus-visible:outline-2 focus-visible:outline-primary'

export function SpendPanel() {
  const [range, setRange] = useState<SpendRange>('today')
  const cost = useQuery({ queryKey: ['di-spend', range], queryFn: () => fetchSpendCost(range) })
  const alerts = useQuery({ queryKey: ['di-spend-alerts'], queryFn: fetchSpendAlerts })
  const unknown = cost.data?.unknown_models ?? []

  return (
    <section className="space-y-4" aria-labelledby="spend-heading">
      <h2 id="spend-heading" className="text-sm font-semibold">Spend</h2>
      <div role="group" aria-label="Spend range" className="flex gap-1">
        {RANGES.map((r) => (
          <Button key={r.id} size="sm" variant="secondary" active={range === r.id} aria-pressed={range === r.id} onClick={() => setRange(r.id)}>
            {r.label}
          </Button>
        ))}
      </div>
      {cost.isPending && <p className="text-sm text-ink-2">Loading spend…</p>}
      {cost.error && <p role="alert" className="text-sm text-danger">{errorMessage(cost.error)}</p>}
      {cost.data && (
        <div className="space-y-2 rounded-xl border border-border bg-panel p-4">
          <p className="text-[20px] font-semibold">{formatINR(cost.data.total.inr)}</p>
          <p className="text-[12px] text-ink-2">
            {costLabel(cost.data.total)} · rate ₹{rateFormat.format(cost.data.rate.usd_inr)} per USD ({cost.data.rate.source}
            {cost.data.rate.as_of ? `, as of ${cost.data.rate.as_of}` : ''})
          </p>
          {!cost.data.complete && unknown.length > 0 && (
            <p className="text-[12px] text-ink-2">Partial: no price for {unknown.join(', ')}.</p>
          )}
          {cost.data.models.length === 0 && <p className="text-sm text-ink-2">No usage in this range.</p>}
          {cost.data.models.length > 0 && (
            <table className="w-full text-left text-[12px]">
              <caption className="sr-only">Cost by model</caption>
              <thead className="text-ink-2"><tr><th scope="col">Model</th><th scope="col">Cost</th><th scope="col">Basis</th></tr></thead>
              <tbody>
                {cost.data.models.map((m) => (
                  <tr key={`${m.model_provider}/${m.model}`}>
                    <td>{m.model_provider}/{m.model}</td>
                    <td>{formatINR(m.cost.inr)}</td>
                    <td>{costLabel(m.cost)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
          {cost.data.notes.map((n) => <p key={n} className="text-[11px] text-ink-2">{n}</p>)}
        </div>
      )}
      <div className="grid gap-3 md:grid-cols-2">
        {alerts.isPending && <p className="text-sm text-ink-2">Loading alerts…</p>}
        {alerts.error && <p role="alert" className="text-sm text-danger">{errorMessage(alerts.error)}</p>}
        {alerts.data && <AlertCard alert={alerts.data.daily} title="Daily" />}
        {alerts.data && <AlertCard alert={alerts.data.monthly} title="Monthly" />}
      </div>
      <EnableSpendAlerts />
      <LimitsForm />
    </section>
  )
}

function AlertCard({ alert, title }: { alert: SpendAlert; title: string }) {
  return (
    <div className="rounded-xl border border-border bg-panel p-3 text-[12px]">
      <div className="flex items-center justify-between">
        <span className="font-medium">{title}</span>
        <span className={`rounded-full px-2 py-0.5 ${alertTone(alert.state)}`}>{alert.state}</span>
      </div>
      <p className="mt-1 text-ink-2">
        {alertAmount(alert)} of {alert.state === 'none' ? 'no limit' : formatINR(alert.limit_inr)} ({alert.label})
        {alert.state !== 'none' && alert.state !== 'unknown' ? `, ${alert.percent}%` : ''}
      </p>
      {alert.partial && alert.unknown_models && alert.unknown_models.length > 0 && (
        <p className="text-ink-2">Unpriced: {alert.unknown_models.join(', ')}</p>
      )}
    </div>
  )
}

function LimitsForm() {
  const qc = useQueryClient()
  const limits = useQuery({ queryKey: ['di-spend-limits'], queryFn: fetchSpendLimits })
  const [daily, setDaily] = useState<string | null>(null)
  const [monthly, setMonthly] = useState<string | null>(null)
  const [formError, setFormError] = useState<string | null>(null)
  const save = useMutation({
    mutationFn: saveSpendLimits,
    onMutate: () => setFormError(null),
    onSuccess: (l) => {
      qc.setQueryData(['di-spend-limits'], l)
      qc.invalidateQueries({ queryKey: ['di-spend-alerts'] })
      setDaily(null)
      setMonthly(null)
    },
  })

  const submit = (e: React.FormEvent) => {
    e.preventDefault()
    setFormError(null)
    const patch = buildLimitsPatch(daily, monthly)
    if ('error' in patch) return setFormError(patch.error)
    save.mutate(patch.body)
  }

  return (
    <form onSubmit={submit} className="space-y-2 rounded-xl border border-border bg-panel p-4">
      <h3 className="text-[13px] font-semibold">Spend limits (₹, 0 means no limit)</h3>
      <p className="text-[12px] text-ink-2">You get a warning at the limit. Work is not stopped.</p>
      {limits.isPending && <p className="text-sm text-ink-2">Loading limits…</p>}
      {limits.error && <p role="alert" className="text-sm text-danger">{errorMessage(limits.error)}</p>}
      {limits.data?.warnings?.map((w) => <p key={w} className="text-[12px] text-ink-2">{w}</p>)}
      {limits.data && (
        <div className="flex flex-wrap items-end gap-3">
          <label className="flex flex-col gap-1 text-[12px]">
            Daily limit (₹)
            <input className={INPUT} inputMode="decimal" value={daily ?? String(limits.data.daily_inr)} onChange={(e) => setDaily(e.target.value)} />
          </label>
          <label className="flex flex-col gap-1 text-[12px]">
            Monthly limit (₹)
            <input className={INPUT} inputMode="decimal" value={monthly ?? String(limits.data.monthly_inr)} onChange={(e) => setMonthly(e.target.value)} />
          </label>
          <Button type="submit" size="sm" variant="soft" disabled={save.isPending}>Save limits</Button>
        </div>
      )}
      <p role="status" className="text-[12px] text-ink-2">{save.isSuccess && !formError ? 'Saved' : ''}</p>
      {(formError || save.error) && (
        <p role="alert" className="text-[12px] text-danger">{formError ?? errorMessage(save.error)}</p>
      )}
    </form>
  )
}
