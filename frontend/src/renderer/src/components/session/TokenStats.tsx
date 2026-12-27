import { useQuery } from '@tanstack/react-query'
import { ChartNoAxesColumn } from 'lucide-react'
import { useEffect, useState } from 'react'
import { IconButton } from '@/components/ui/IconButton'
import { Popover } from '@/components/ui/Popover'
import { useToast } from '@/components/ui/toast'
import { fetchDIQuota, type QuotaSnapshot, type QuotaWindow } from '@/lib/api/dicoding'
import type { Session } from '@/lib/api/types'
import { formatTokens } from '@/lib/format/tokens'
import { useContextWindow } from '@/lib/models'
import { inputTokens, totalUsageTokens } from '@/lib/usageDaily'

// Titlebar token meter: an icon that unfolds into the session's cumulative
// token fields plus the live context-window fill.
export function TokenStats({ session }: { session: Session }) {
  const [open, setOpen] = useState(false)
  const contextWindow = useContextWindow(session)
  const usage = session.usage
  const input = usage ? inputTokens(usage) : 0
  const output = usage?.output_tokens ?? 0
  const cached = usage?.cached_input_tokens ?? 0
  const cacheWrite = usage?.cached_write_tokens ?? 0
  const reasoning = usage?.reasoning_output_tokens ?? 0
  const total = usage ? totalUsageTokens(usage) : 0
  const context = usage?.context_tokens ?? 0
  const agent = session.runtime_ref?.agent?.trim().toLowerCase() ?? ''
  // Live subscription limits (CodexBar), polled while the window is in front
  // so the titlebar chip and limit warnings stay current.
  const quotaQ = useQuery({
    queryKey: ['di-quota', 'titlebar'],
    queryFn: () => fetchDIQuota(false),
    enabled: agent !== '',
    staleTime: 30_000,
    refetchInterval: 60_000,
  })
  const provider = agent ? quotaQ.data?.providers.find((item) => item.provider === (QUOTA_PROVIDER[agent] ?? agent)) : undefined
  const lowest = lowestLeft(provider)
  useLimitWarning(provider)
  const hasTokens = input + output + cached + cacheWrite + reasoning + total + context > 0
  if (!hasTokens && !agent) return null

  const pct = contextWindow && context > 0 ? Math.min(100, Math.round((context / contextWindow) * 100)) : null

  return (
    <Popover
      open={open}
      onClose={() => setOpen(false)}
      placement="below"
      trigger={
        lowest === undefined ? (
          <IconButton
            size="sm"
            title="Token usage"
            aria-label="Token usage"
            onClick={() => setOpen((value) => !value)}
          >
            <ChartNoAxesColumn size={15} />
          </IconButton>
        ) : (
          <button
            type="button"
            title={`Token usage · lowest plan limit ${lowest}% left`}
            aria-label={`Token usage, lowest plan limit ${lowest}% left`}
            onClick={() => setOpen((value) => !value)}
            className="flex h-7 cursor-pointer items-center gap-1.5 rounded-md px-1.5 text-ink-2 transition-colors duration-150 hover:bg-surface-2 hover:text-ink"
          >
            <ChartNoAxesColumn size={15} />
            <span className={`size-1.5 rounded-full ${leftTone(lowest)}`} aria-hidden />
            <span className="font-mono text-[11px] tabular-nums">{lowest}%</span>
          </button>
        )
      }
    >
      <div className="flex min-w-[220px] flex-col gap-1 px-2 py-1.5">
        {agent ? (
          <LimitsSection agent={agent} snapshot={quotaQ.data} loading={quotaQ.isPending} failed={quotaQ.isError} />
        ) : null}
        {total > 0 ? <StatRow label="Total" value={formatTokens(total)} /> : null}
        <StatRow label="Input" value={formatTokens(input)} />
        <StatRow label="Cache read" value={formatTokens(cached)} />
        {cacheWrite > 0 ? <StatRow label="Cache write" value={formatTokens(cacheWrite)} /> : null}
        <StatRow label="Output" value={formatTokens(output)} />
        {reasoning > 0 ? <StatRow label="Reasoning" value={formatTokens(reasoning)} /> : null}
        {cacheWrite > 0 ? (
          <div className="mt-0.5 text-[10px] leading-tight text-ink-3">Cache write counts inside Input.</div>
        ) : null}
        {context > 0 ? (
          <>
            <StatRow
              label="Latest context"
              value={
                contextWindow
                  ? `${formatTokens(context)} / ${formatTokens(contextWindow)}`
                  : formatTokens(context)
              }
            />
            {pct !== null ? (
              <div className="mt-0.5 flex items-center gap-2">
                <div className="h-1 flex-1 overflow-hidden rounded-full bg-surface-2">
                  <div className="h-full rounded-full bg-primary" style={{ width: `${pct}%` }} />
                </div>
                <span className="font-mono text-[10px] leading-none text-ink-3">{pct}%</span>
              </div>
            ) : null}
          </>
        ) : null}
      </div>
    </Popover>
  )
}

function StatRow({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex items-baseline justify-between gap-4 text-[11px] leading-tight">
      <span className="text-ink-2">{label}</span>
      <span className="font-mono text-ink">{value}</span>
    </div>
  )
}

type ProviderQuota = QuotaSnapshot['providers'][number]

// Agent runtime ids to CodexBar provider ids. ponytail: identity map plus the
// one alias we know; extend when another agent bills against a different plan.
const QUOTA_PROVIDER: Record<string, string> = { 'claude-code': 'claude' }

function LimitsSection({
  agent,
  snapshot,
  loading,
  failed,
}: {
  agent: string
  snapshot?: QuotaSnapshot
  loading: boolean
  failed: boolean
}) {
  const id = QUOTA_PROVIDER[agent] ?? agent
  const p: ProviderQuota | undefined = snapshot?.providers.find((item) => item.provider === id)
  const windows = p ? [p.session, p.weekly, ...(p.extra ?? [])].filter((w): w is QuotaWindow => !!w) : []
  let note = ''
  if (loading) note = 'Loading limits…'
  else if (failed) note = 'Limits unavailable'
  else if (snapshot && !snapshot.codexbar_available) note = 'Install CodexBar for live limits'
  else if (p?.error) note = p.error
  else if (windows.length === 0) note = 'No subscription limits for this agent'
  return (
    <div className="mb-1 flex flex-col gap-1.5 border-b border-border pb-2">
      <div className="flex items-baseline justify-between text-[10px] uppercase tracking-wide text-ink-3">
        <span>Plan limits</span>
        {p?.availability === 'stale' ? <span className="normal-case tracking-normal">stale</span> : null}
      </div>
      {note ? <div className="text-[11px] leading-tight text-ink-3">{note}</div> : null}
      {windows.map((w) => (
        <LimitRow key={w.label} window={w} />
      ))}
    </div>
  )
}

function limitLabel(w: QuotaWindow): string {
  if (w.window_minutes === 300 || w.label === 'Session') return 'Session (5h)'
  return w.label
}

const windowLeft = (w: QuotaWindow) => w.remaining_percent ?? (w.used_percent !== undefined ? 100 - w.used_percent : undefined)

export const leftTone = (left: number | undefined) =>
  left === undefined ? 'bg-ink-3' : left >= 50 ? 'bg-ok' : left >= 20 ? 'bg-running' : 'bg-danger'

// Lowest "% left" across the provider's windows, for the titlebar chip.
export function lowestLeft(p?: ProviderQuota): number | undefined {
  const lefts = (p ? [p.session, p.weekly, ...(p.extra ?? [])] : [])
    .filter((w): w is QuotaWindow => !!w)
    .map(windowLeft)
    .filter((v): v is number => v !== undefined)
  return lefts.length ? Math.round(Math.min(...lefts)) : undefined
}

// Backend alert levels (thresholds editable in Settings > Usage), mildest first.
const LEVELS = ['ok', 'notice', 'checkpoint', 'handoff', 'exhausted'] as const
const LEVEL_TEXT: Record<string, string> = {
  notice: 'is getting low',
  checkpoint: 'is low — a good point to checkpoint',
  handoff: 'is nearly out — consider handing off',
  exhausted: 'is used up',
}

// Warn once per crossing into a worse level; a better level (a window reset)
// is stored silently so the next drop warns again.
export function limitWarning(prev: string | undefined, level: string): { warn: boolean; store: string } | null {
  const now = LEVELS.indexOf(level as (typeof LEVELS)[number])
  if (now < 0 || level === prev) return null
  const before = LEVELS.indexOf((prev ?? 'ok') as (typeof LEVELS)[number])
  return { warn: now > Math.max(before, 0), store: level }
}

const WARNED_KEY = 'dicoding.limitWarned.v1'

function useLimitWarning(p?: ProviderQuota) {
  const toast = useToast()
  const provider = p?.provider
  const level = p?.alert
  useEffect(() => {
    if (!provider || !level) return
    let warned: Record<string, string>
    try {
      warned = JSON.parse(globalThis.localStorage?.getItem(WARNED_KEY) ?? '{}') ?? {}
    } catch {
      warned = {}
    }
    const step = limitWarning(warned[provider], level)
    if (!step) return
    // Shared storage across windows: the first window to see the crossing claims it.
    globalThis.localStorage?.setItem(WARNED_KEY, JSON.stringify({ ...warned, [provider]: step.store }))
    if (!step.warn) return
    const message = `${provider[0].toUpperCase()}${provider.slice(1)} plan limit ${LEVEL_TEXT[level]}`
    toast(message, level === 'notice' ? 'ok' : 'danger')
    if (typeof Notification !== 'undefined' && Notification.permission !== 'denied') {
      new Notification('Plan limit', { body: message })
    }
  }, [provider, level, toast])
}

function LimitRow({ window: w }: { window: QuotaWindow }) {
  const left = windowLeft(w)
  const leftRounded = left === undefined ? undefined : Math.round(left)
  const tone = leftTone(left)
  return (
    <div className="flex flex-col gap-0.5">
      <div className="flex items-baseline justify-between gap-4 text-[11px] leading-tight">
        <span className="text-ink-2">{limitLabel(w)}</span>
        <span className="font-mono text-ink">{leftRounded === undefined ? '—' : `${leftRounded}% left`}</span>
      </div>
      {leftRounded !== undefined ? (
        <div className="h-1 overflow-hidden rounded-full bg-surface-2">
          <div className={`h-full rounded-full ${tone}`} style={{ width: `${leftRounded}%` }} />
        </div>
      ) : null}
      {w.reset_countdown ? (
        <div className="text-[10px] leading-tight text-ink-3" title={w.reset_description}>
          Resets in {w.reset_countdown}
        </div>
      ) : null}
    </div>
  )
}
