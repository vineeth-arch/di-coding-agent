import { useQueryClient } from '@tanstack/react-query'
import { BellOff, BellRing } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { MenuRow } from '@/components/ui/Popover'
import { useToast } from '@/components/ui/toast'
import { setSessionSnooze } from '@/lib/api/sessions'
import type { Session } from '@/lib/api/types'
import { useWindowEvent } from '@/lib/hooks/useWindowEvent'
import { invalidateSessionLists } from '@/lib/query/invalidate'
import { isSnoozed, nextSnoozeEnd, snoozeUntil, type SnoozeChoice } from './sidebarSessionModel'

const CHOICES: { id: SnoozeChoice; label: string }[] = [
  { id: 'later', label: 'Later today' },
  { id: 'tomorrow', label: 'Tomorrow' },
  { id: 'week', label: 'Next Monday' },
]

export function snoozeTimeLabel(until: number, now = new Date()): string {
  const at = new Date(until)
  const time = at.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' })
  if (at.toDateString() === now.toDateString()) return time
  const soon = until - now.getTime() < 7 * 24 * 60 * 60 * 1000
  const day = at.toLocaleDateString(undefined, soon ? { weekday: 'short' } : { month: 'short', day: 'numeric' })
  return `${day} ${time}`
}

// The clock the list is filtered by. It moves when the next snooze ends, on
// focus and wake, and at least once a minute: long timers drift over sleep and
// overflow past 24.8 days.
export function useSidebarNow(sessions: Session[]): Date {
  const [now, setNow] = useState(() => new Date())
  const next = nextSnoozeEnd(sessions, now)
  const tick = () => setNow(new Date())
  useWindowEvent('focus', tick)
  useEffect(() => {
    document.addEventListener('visibilitychange', tick)
    return () => document.removeEventListener('visibilitychange', tick)
  }, [])
  useEffect(() => {
    const wait = Math.max(0, Math.min(next === undefined ? 60_000 : next - Date.now(), 60_000))
    const timer = setTimeout(tick, wait)
    return () => clearTimeout(timer)
  }, [next, now])
  return now
}

function useSnooze(session: Session, title: string, stays: boolean) {
  const queryClient = useQueryClient()
  const toast = useToast()
  const save = (until: number) =>
    setSessionSnooze(session.id, until)
      .then(() => invalidateSessionLists(queryClient, { session: session.id }))
  const fail = (error: unknown) =>
    toast(error instanceof Error ? error.message : 'Could not snooze the thread', 'danger')
  // The row may be gone by the time the toast or the request finishes.
  return (until: number) => {
    const before = session.snoozed_until_ms ?? 0
    void save(until).then(() => {
      if (!until) return
      toast(
        <span className="flex items-center gap-3">
          Snoozed {title} until {snoozeTimeLabel(until)}
          {stays ? '. It stays listed while open or active.' : null}
          <Button size="sm" variant="soft" onClick={() => void save(before).catch(fail)}>
            Undo
          </Button>
        </span>,
      )
    }, fail)
  }
}

export function SnoozeMenuRows({
  session,
  title,
  stays,
  onClose,
}: {
  session: Session
  title: string
  // Whether the thread stays in the list for now despite being snoozed.
  stays: boolean
  onClose: () => void
}) {
  const snooze = useSnooze(session, title, stays)
  const now = new Date()
  const choose = (until: number) => {
    onClose()
    snooze(until)
  }
  if (isSnoozed(session, now)) {
    return (
      <MenuRow onClick={() => choose(0)}>
        <span className="flex items-center gap-2">
          <BellRing size={13} />
          End snooze
        </span>
      </MenuRow>
    )
  }
  return (
    <div className="my-1 border-t border-border/60 pt-1">
      <p className="px-2.5 py-1 text-[11px] font-medium text-ink-3">Snooze</p>
      {CHOICES.map((choice) => {
        const until = snoozeUntil(choice.id, now)
        return (
          <MenuRow
            key={choice.id}
            onClick={() => choose(snoozeUntil(choice.id, new Date()))}
            trailing={<span className="pl-3 text-[12px] text-ink-3">{snoozeTimeLabel(until, now)}</span>}
          >
            <span className="flex items-center gap-2">
              <BellOff size={13} />
              {choice.label}
            </span>
          </MenuRow>
        )
      })}
    </div>
  )
}
