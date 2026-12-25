import type { SpendAlert, SpendAlerts } from '@/lib/api/dicoding'

export const SPEND_POLL_MS = 10 * 60 * 1000
export const SEEN_KEY = 'di.spendAlerts.seen'

// Whole rupees without decimals, otherwise 2 decimals, Indian grouping.
function rupees(v: number): string {
  const whole = Number.isInteger(v)
  return `₹${new Intl.NumberFormat('en-IN', { minimumFractionDigits: whole ? 0 : 2, maximumFractionDigits: 2 }).format(v)}`
}

export type SpendNotice = { key: string; title: string; body: string }

function notice(name: 'Daily' | 'Monthly', a: SpendAlert | undefined): SpendNotice | null {
  if (!a || (a.state !== 'warn' && a.state !== 'exceeded') || !(a.limit_inr > 0)) return null
  const pct = Math.round(a.percent)
  const body = `${name} spend ${a.partial ? 'at least ' : ''}${rupees(a.spent_inr)} of ${rupees(a.limit_inr)} (${pct}%)`
  return {
    key: `${name.toLowerCase()}|${a.period}|${a.state}`,
    title: a.state === 'exceeded' ? `${name} spend limit exceeded` : `${name} spend nearing limit`,
    body,
  }
}

// Notices not yet shown for this period and state. Silent when no limits are set.
export function pendingNotices(alerts: SpendAlerts | undefined | null, seen: ReadonlySet<string>): SpendNotice[] {
  if (!alerts) return []
  return [notice('Daily', alerts.daily), notice('Monthly', alerts.monthly)]
    .filter((n): n is SpendNotice => n !== null && !seen.has(n.key))
}

export function loadSeen(store: Pick<Storage, 'getItem'>): Set<string> {
  try {
    const v: unknown = JSON.parse(store.getItem(SEEN_KEY) ?? '[]')
    return new Set(Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : [])
  } catch {
    return new Set()
  }
}

export function saveSeen(store: Pick<Storage, 'setItem'>, seen: ReadonlySet<string>): void {
  try {
    store.setItem(SEEN_KEY, JSON.stringify([...seen]))
  } catch {
    /* storage unavailable: worst case a repeat notification */
  }
}
