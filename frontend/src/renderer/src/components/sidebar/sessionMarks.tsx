import { type QueryClient, useQueryClient } from '@tanstack/react-query'
import { Check, Ellipsis, Eye, Pause, X } from 'lucide-react'
import { useCallback, useSyncExternalStore } from 'react'
import { useToast } from '@/components/ui/toast'
import { setSessionMark as saveSessionMark } from '@/lib/api/sessions'
import type { Session } from '@/lib/api/types'
import { invalidateSessionLists } from '@/lib/query/invalidate'
import { keys } from '@/lib/query/keys'

// The person's own status for a thread ("is this chat done?"), stored on the
// thread (`user_mark`) so it follows them across windows and restarts.
export type SessionMark = 'done' | 'in_progress' | 'review' | 'on_hold' | 'blocked'

export const SESSION_MARKS: { id: SessionMark; label: string }[] = [
  { id: 'done', label: 'Done' },
  { id: 'in_progress', label: 'In progress' },
  { id: 'review', label: 'Needs review' },
  { id: 'on_hold', label: 'On hold' },
  { id: 'blocked', label: 'Blocked' },
]

export const markLabel = (mark: SessionMark) => SESSION_MARKS.find((m) => m.id === mark)?.label ?? mark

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

// Marks only live in the local store; cloud threads keep their own record and
// the cloud API has no mark field yet.
export const canMark = (session: Pick<Session, 'backend'>) => session.backend !== 'cloud'

export function sessionMarkOf(session: Pick<Session, 'user_mark'>): SessionMark | null {
  return session.user_mark ? session.user_mark : null
}

// Optimistic overlay: a picked mark shows on every row at once, then gives way
// to the server value once the session lists refetch.
const pending = new Map<string, SessionMark | null>()
const listeners = new Set<() => void>()
let version = 0
const notify = () => {
  version++
  listeners.forEach((fn) => fn())
}
const subscribe = (fn: () => void) => {
  listeners.add(fn)
  return () => listeners.delete(fn)
}

export function useSessionMark(session: Pick<Session, 'id' | 'user_mark'>): SessionMark | null {
  useSyncExternalStore(subscribe, () => version, () => version)
  return pending.has(session.id) ? (pending.get(session.id) ?? null) : sessionMarkOf(session)
}

export async function writeMark(queryClient: QueryClient, id: string, mark: SessionMark | null) {
  pending.set(id, mark)
  notify()
  try {
    const saved = await saveSessionMark(id, mark ?? '')
    // A backend that predates marks answers 200 without the field; say so
    // instead of letting the mark vanish on the next refresh.
    if ((saved?.user_mark ?? '') !== (mark ?? '')) {
      throw new Error('The mark was not saved: the running backend is out of date. Quit other copies of the app and restart it.')
    }
    await invalidateSessionLists(queryClient, { session: id })
  } finally {
    pending.delete(id)
    notify()
  }
}

export function useSetSessionMark() {
  const queryClient = useQueryClient()
  const toast = useToast()
  return useCallback(
    (id: string, mark: SessionMark | null) => {
      writeMark(queryClient, id, mark).catch((error: unknown) => {
        toast(error instanceof Error ? error.message : 'Could not save the mark', 'danger')
      })
    },
    [queryClient, toast],
  )
}

// One-time move of marks saved by the first version (browser storage) onto
// their threads. Unknown or deleted threads are dropped with the key.
const LEGACY_KEY = 'dicoding.sessionMarks.v1'

export async function migrateLegacyMarks(queryClient: QueryClient, save = saveSessionMark) {
  let legacy: Record<string, string>
  try {
    legacy = JSON.parse(globalThis.localStorage?.getItem(LEGACY_KEY) ?? '{}') ?? {}
  } catch {
    legacy = {}
  }
  const entries = Object.entries(legacy).filter(([, mark]) => SESSION_MARKS.some((m) => m.id === mark))
  await Promise.allSettled(entries.map(([id, mark]) => save(id, mark as SessionMark)))
  globalThis.localStorage?.removeItem(LEGACY_KEY)
  if (entries.length) invalidateSessionLists(queryClient)
  return entries.length
}

// The thread the window is showing, from a `/sessions/<id>` path.
export function threadIdFromPath(pathname: string): string | null {
  return /^\/sessions\/([^/]+)/.exec(pathname)?.[1] ?? null
}

// Mark the open thread (command palette, ⌘⇧D). Uses the cached thread so the
// toggle knows its current mark without a request.
export function useMarkOpenThread() {
  const queryClient = useQueryClient()
  const setMark = useSetSessionMark()
  return useCallback(
    (pathname: string, mark: SessionMark | null | 'toggle-done') => {
      const id = threadIdFromPath(pathname)
      if (!id) return false
      const session = queryClient.getQueryData<Session>(keys.session(id))
      if (session && !canMark(session)) return false
      const current = pending.has(id) ? (pending.get(id) ?? null) : session ? sessionMarkOf(session) : null
      setMark(id, mark === 'toggle-done' ? (current === 'done' ? null : 'done') : mark)
      return true
    },
    [queryClient, setMark],
  )
}

// Inline picker for the Overview panel: one badge per mark, the current one
// ringed; clicking it again clears the mark.
export function MarkPicker({ session }: { session: Pick<Session, 'id' | 'user_mark' | 'backend'> }) {
  const mark = useSessionMark(session)
  const setMark = useSetSessionMark()
  if (!canMark(session)) return null
  return (
    <div className="flex items-center gap-2 rounded-xl border border-border/60 bg-surface px-3 py-2">
      <span className="min-w-0 flex-1 truncate text-[12px] text-ink-2">{mark ? markLabel(mark) : 'No mark'}</span>
      {SESSION_MARKS.map((m) => (
        <button
          key={m.id}
          type="button"
          title={m.id === mark ? `Clear ${m.label}` : `Mark ${m.label}`}
          aria-label={m.id === mark ? `Clear ${m.label}` : `Mark ${m.label}`}
          aria-pressed={m.id === mark}
          onClick={() => setMark(session.id, m.id === mark ? null : m.id)}
          className={`grid size-6 cursor-pointer place-items-center rounded-full transition-[transform,opacity] duration-150 hover:scale-110 active:scale-95 ${
            m.id === mark ? 'ring-2 ring-primary/50 ring-offset-1 ring-offset-surface' : mark ? 'opacity-40 hover:opacity-100' : ''
          }`}
        >
          <MarkBadge mark={m.id} />
        </button>
      ))}
    </div>
  )
}
