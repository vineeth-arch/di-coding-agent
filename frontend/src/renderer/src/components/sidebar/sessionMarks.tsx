import { Check, Ellipsis, Eye, Pause, X } from 'lucide-react'
import { useSyncExternalStore } from 'react'

// Manual, personal thread marks set from the sidebar ("is this chat done?").
// ponytail: localStorage per device; move to the session record when marks must sync across machines.
export type SessionMark = 'done' | 'in_progress' | 'review' | 'on_hold' | 'blocked'

export const SESSION_MARKS: { id: SessionMark; label: string }[] = [
  { id: 'done', label: 'Done' },
  { id: 'in_progress', label: 'In progress' },
  { id: 'review', label: 'Needs review' },
  { id: 'on_hold', label: 'On hold' },
  { id: 'blocked', label: 'Blocked' },
]

// Solid, saturated discs so the state reads at a glance in light and dark themes.
const BADGE: Record<SessionMark, { icon: typeof Check; bg: string; fill?: boolean }> = {
  done: { icon: Check, bg: 'bg-[#22c55e]' },
  in_progress: { icon: Ellipsis, bg: 'bg-[#3b82f6]' },
  review: { icon: Eye, bg: 'bg-[#a855f7]' },
  on_hold: { icon: Pause, bg: 'bg-[#f59e0b]', fill: true },
  blocked: { icon: X, bg: 'bg-[#ef4444]' },
}

export function MarkBadge({ mark }: { mark: SessionMark }) {
  const { icon: Icon, bg, fill } = BADGE[mark]
  return (
    <span className={`grid size-[15px] shrink-0 place-items-center rounded-full text-white shadow-sm ${bg}`}>
      <Icon size={10} strokeWidth={3} className={fill ? 'fill-current' : ''} />
    </span>
  )
}

const KEY = 'dicoding.sessionMarks.v1'
const listeners = new Set<() => void>()
let cache: Record<string, SessionMark> | null = null

function read(): Record<string, SessionMark> {
  if (cache) return cache
  try {
    cache = JSON.parse(globalThis.localStorage?.getItem(KEY) ?? '{}') ?? {}
  } catch {
    cache = {}
  }
  return cache ?? {}
}

export function setSessionMark(sessionId: string, mark: SessionMark | null) {
  const next = { ...read() }
  if (mark) next[sessionId] = mark
  else delete next[sessionId]
  cache = next
  try {
    globalThis.localStorage?.setItem(KEY, JSON.stringify(next))
  } catch {
    // storage full or unavailable: keep the in-memory mark for this run
  }
  listeners.forEach((fn) => fn())
}

function subscribe(fn: () => void) {
  listeners.add(fn)
  const onStorage = (e: StorageEvent) => {
    if (e.key !== KEY) return
    cache = null
    fn()
  }
  globalThis.addEventListener?.('storage', onStorage)
  return () => {
    listeners.delete(fn)
    globalThis.removeEventListener?.('storage', onStorage)
  }
}

export function useSessionMark(sessionId: string): SessionMark | null {
  return useSyncExternalStore(subscribe, () => read()[sessionId] ?? null, () => null)
}
