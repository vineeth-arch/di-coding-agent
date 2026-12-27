import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { fetchSpendCost, type SpendRange } from '@/lib/api/dicoding'
import { dailyUsageQuery } from '@/lib/api/sessions'
import { formatTokens } from '@/lib/format/tokens'
import { Segmented } from '@/components/ui/Segmented'
import { sumUsage, totalUsageTokens } from '@/lib/usageDaily'
import { type ConfigFileBridge, contextBreakdown, type ContextUsageInput, estimateTokens, formatInr, memoryFiles } from './configFiles'
import { Notice } from './shared'

type Paths = { configDir: string; projectDir: string | null }

/** Live usage of the open thread; Opus passes it from the active session (Usage.context_tokens / context_window_tokens). */
export type ThreadContextUsage = ContextUsageInput

export function ContextPanel({ bridge, paths, usage }: { bridge: ConfigFileBridge; paths: Paths; usage?: ThreadContextUsage }) {
  const [memoryTokens, setMemoryTokens] = useState<number | null>(null)
  useEffect(() => {
    let live = true
    Promise.all(memoryFiles(paths.configDir, paths.projectDir).map((f) => bridge.readText(f.path).catch(() => null))).then((texts) => {
      if (live) setMemoryTokens(texts.reduce((n, t) => n + (t ? estimateTokens(t) : 0), 0))
    })
    return () => { live = false }
  }, [bridge, paths.configDir, paths.projectDir])

  if (!usage?.contextTokens) return <Notice>No context reported for this thread yet. Send a message first.</Notice>
  const b = contextBreakdown(usage, memoryTokens ?? 0)
  return (
    <div className="space-y-3">
      <p className="text-[13px] text-ink">
        {formatTokens(b.used)} tokens in context
        {b.window ? ` of ${formatTokens(b.window)} (${b.percent}%)` : ' (window size not reported)'}
      </p>
      {b.window ? (
        <div role="img" aria-label={`${b.percent}% of context used`} className="h-2 overflow-hidden rounded-full bg-surface-2">
          <div className="h-full bg-primary" style={{ width: `${b.percent}%` }} />
        </div>
      ) : null}
      <dl className="grid grid-cols-[1fr_auto] gap-x-6 gap-y-1 text-[13px]">
        <dt className="text-ink-2">CLAUDE.md memory (approx.)</dt>
        <dd className="text-ink">{memoryTokens === null ? '…' : formatTokens(b.memoryTokens)}</dd>
        <dt className="text-ink-2">Conversation, tools and system</dt>
        <dd className="text-ink">{formatTokens(b.otherTokens)}</dd>
      </dl>
    </div>
  )
}

const RANGES: { value: SpendRange; label: string }[] = [
  { value: 'today', label: 'Today' },
  { value: '7d', label: '7 days' },
  { value: '30d', label: '30 days' },
]
const DAYS: Record<SpendRange, number> = { today: 1, '7d': 7, '30d': 30 }

export function CostPanel() {
  const [range, setRange] = useState<SpendRange>('today')
  const cost = useQuery({ queryKey: ['claude-config', 'spend', range], queryFn: () => fetchSpendCost(range) })
  const daily = useQuery(dailyUsageQuery({ days: DAYS[range] }))
  const totals = sumUsage(daily.data ?? [])
  return (
    <div className="space-y-3">
      <Segmented<SpendRange> layoutId="cost-range" value={range} onChange={setRange} options={RANGES} />
      {cost.isError ? <Notice tone="danger">Could not load spend.</Notice> : (
        <p className="text-[13px] text-ink">
          {cost.data ? formatInr(cost.data.total.inr) : '…'}
          <span className="text-ink-3">{cost.data?.total.label ? `  ${cost.data.total.label}` : ''}</span>
        </p>
      )}
      <dl className="grid grid-cols-[1fr_auto] gap-x-6 gap-y-1 text-[13px]">
        <dt className="text-ink-2">Total tokens</dt>
        <dd className="text-ink">{formatTokens(totalUsageTokens(totals))}</dd>
        <dt className="text-ink-2">Output tokens</dt>
        <dd className="text-ink">{formatTokens(totals.output_tokens ?? 0)}</dd>
        <dt className="text-ink-2">Cache reads</dt>
        <dd className="text-ink">{formatTokens(totals.cached_input_tokens ?? 0)}</dd>
      </dl>
      {cost.data && (!cost.data.complete || cost.data.notes.length > 0) ? (
        <Notice>{cost.data.notes.join(' ') || 'Some models have no known price, so the total is partial.'}</Notice>
      ) : null}
    </div>
  )
}
