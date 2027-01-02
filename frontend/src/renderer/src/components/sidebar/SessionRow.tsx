import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useLocation, useNavigate } from '@tanstack/react-router'
import { Archive, Circle, Cloud, CornerDownRight, Folder, FolderMinus, Pencil, Pin, Trash2 } from 'lucide-react'
import { type ReactNode, useRef, useState } from 'react'
import { SessionHoverDetails } from '@/components/sidebar/SessionHoverDetails'
import { ActiveRowHighlight } from '@/components/sidebar/SidebarScroll'
import { Button } from '@/components/ui/Button'
import { HoverCard } from '@/components/ui/HoverCard'
import { Input } from '@/components/ui/Input'
import { discardThreadDrafts } from '@/components/session/stash'
import { KeyboardShortcut } from '@/components/ui/KeyboardShortcut'
import { Modal } from '@/components/ui/Modal'
import { ContextMenu, MenuRow } from '@/components/ui/Popover'
import { useToast } from '@/components/ui/toast'
import { WorkingMatrix } from '@/components/ui/WorkingMatrix'
import { projectsQuery } from '@/lib/api/projects'
import {
  deleteSession,
  setSessionArchived,
  setSessionPinned,
  setSessionTitle,
} from '@/lib/api/sessions'
import type { Session } from '@/lib/api/types'
import { useIsCloudViewer } from '@/lib/cloudSession'
import { useContextMenuTrigger } from '@/lib/hooks/useContextMenuTrigger'
import { progressTitle, useThreadProgress } from '@/lib/threadProgress'
import { invalidateSessionLists } from '@/lib/query/invalidate'
import { RuntimeBadge } from './RuntimeBadge'
import { isSnoozed } from './sidebarSessionModel'
import { SnoozeMenuRows, snoozeTimeLabel } from './sidebarSnooze'
import { canMark, MarkBadge, markLabel, SESSION_MARKS, type SessionMark, useSessionMark, useSetSessionMark } from './sessionMarks'
import { endThreadDrag, startThreadDrag, useMoveThread } from './threadDrop'

// Auto-generated chat slugs (chat-2026-06-06-153125) carry no scannable
// signal; turn them into a friendly date label instead.
export function sessionLabel(session: Session): string {
  if (session.title) return session.title
  if (session.slug && !session.slug.startsWith('chat-')) return session.slug
  const created = new Date(session.created_at)
  if (Number.isNaN(created.getTime())) return session.slug || session.id
  const sameDay = created.toDateString() === new Date().toDateString()
  const when = sameDay
    ? created.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' })
    : created.toLocaleDateString(undefined, { month: 'short', day: 'numeric' })
  return `Chat · ${when}`
}

// Indicators and the hover actions that replace them share one slot size, so
// the swap never moves anything sideways.
const SLOT_CLASS = 'grid size-5 place-items-center'

function isCoarsePointer() {
  return window.matchMedia?.('(pointer: coarse)').matches === true
}

// Running, failed and unread are the same kind of fact, so they share the
// trailing dot column rather than sitting on opposite sides of the row. Unread
// follows the Feed: a finished turn nobody has opened yet.
export function stateDot(session: Pick<Session, 'status' | 'unread' | 'error'>): { title: string; className: string } | null {
  if (session.status === 'running') return { title: 'Running', className: 'bg-running' }
  if (session.status === 'error') {
    return { title: session.error ? `Failed: ${session.error}` : 'Failed', className: 'bg-danger' }
  }
  if (session.status === 'idle' && session.unread) return { title: 'Unread reply', className: 'bg-primary' }
  return null
}

// A thread's state in its slot: a working matrix while it runs (ringed by its
// plan's progress once it has one), a dot otherwise.
export function StateMark({ session, className }: { session: Pick<Session, 'id' | 'status' | 'unread' | 'error' | 'updated_at'>; className: string }) {
  const state = stateDot(session)
  const running = session.status === 'running'
  const progress = useThreadProgress(session.id, running)
  if (!state) return null
  const title = progress ? `${state.title} · ${progressTitle(progress)}` : state.title
  return (
    <span role="img" title={title} aria-label={title} className={className}>
      {running && progress ? (
        <ProgressRing done={progress.done} total={progress.total}>
          <WorkingMatrix size={8} pattern="ripple" step={session.updated_at} />
        </ProgressRing>
      ) : running ? (
        <WorkingMatrix size={12} pattern="ripple" step={session.updated_at} />
      ) : (
        <span className={`size-1.5 rounded-full ${state.className}`} />
      )}
    </span>
  )
}

// Share of the thread's plan that is done, drawn round the working mark.
export function ProgressRing({ done, total, children }: { done: number; total: number; children?: ReactNode }) {
  const r = 7
  const c = 2 * Math.PI * r
  return (
    <span className="relative grid size-4 place-items-center">
      <svg viewBox="0 0 16 16" className="absolute inset-0 -rotate-90" aria-hidden>
        <circle cx="8" cy="8" r={r} fill="none" strokeWidth="1.5" className="stroke-surface-2" />
        <circle
          cx="8"
          cy="8"
          r={r}
          fill="none"
          strokeWidth="1.5"
          strokeLinecap="round"
          strokeDasharray={c}
          strokeDashoffset={c * (1 - Math.min(done / total, 1))}
          className="stroke-ok transition-[stroke-dashoffset] duration-500"
        />
      </svg>
      {children}
    </span>
  )
}

export function SessionRow({
  session,
  child = false,
  groupKey,
  shortcut,
  showRuntimeBadge = true,
  reserveIconSpace,
  showReturn = false,
}: {
  session: Session
  child?: boolean
  groupKey?: string
  shortcut?: number
  showRuntimeBadge?: boolean
  reserveIconSpace: boolean
  // Say when a snoozed thread comes back.
  showReturn?: boolean
}) {
  const isViewer = useIsCloudViewer()
  const readOnlyCloud = session.backend === 'cloud' && isViewer
  const title = sessionLabel(session)
  const state = stateDot(session)
  const mark = useSessionMark(session)
  const markable = canMark(session) && !readOnlyCloud
  const runsInCloud = session.backend === 'cloud'
  const [rename, setRename] = useState<null | 'inline' | 'modal'>(null)
  const [menu, setMenu] = useState<{ x: number; y: number } | null>(null)
  const menuTriggers = useContextMenuTrigger(setMenu)
  const startRename = () => setRename(isCoarsePointer() ? 'modal' : 'inline')
  const inlineEditing = rename === 'inline'
  const showActions = !shortcut && !readOnlyCloud
  const movable = !child && !readOnlyCloud && !inlineEditing
  const icon = child ? (
    <CornerDownRight size={12} className="text-ink-3" />
  ) : showRuntimeBadge && session.runtime === 'acp' ? (
    <RuntimeBadge session={session} compact />
  ) : null

  return (
    <>
      <HoverCard
        disabled={rename !== null || menu !== null}
        content={<SessionHoverDetails session={session} title={title} />}
      >
        <Link
          to="/sessions/$sessionId"
          params={{ sessionId: session.id }}
          className="group relative flex h-[30px] select-none items-center gap-2 rounded-lg px-2.5 text-[13px] text-ink transition-colors duration-150 [-webkit-touch-callout:none] max-sm:h-11 max-sm:gap-2.5 max-sm:px-3 max-sm:text-[15px]"
          inactiveProps={{ className: 'hover:bg-list-hover' }}
          draggable={movable}
          onDragStart={movable ? (event) => startThreadDrag(event, { session, from: groupKey }) : undefined}
          onDragEnd={endThreadDrag}
          {...menuTriggers}
        >
          {({ isActive }) => (
            <>
              {isActive ? <ActiveRowHighlight layoutId="sidebar-session" /> : null}
              {!session.pinned && (reserveIconSpace || icon) ? (
                <span className="relative grid size-[18px] shrink-0 place-items-center">
                  <span>{icon}</span>
                </span>
              ) : null}
              {markable ? <MarkSlot session={session} mark={mark} /> : null}
              {inlineEditing ? (
                <RenameField session={session} onDone={() => setRename(null)} />
              ) : (
                <>
                  <span className="min-w-0 flex-1 truncate-fade">
                    {title}
                  </span>
                  {showReturn && isSnoozed(session, new Date()) ? (
                    <span className="shrink-0 text-[11px] text-ink-3">
                      <span className="sr-only">Returns </span>
                      {snoozeTimeLabel(session.snoozed_until_ms!)}
                    </span>
                  ) : null}
                  {shortcut ? (
                    <KeyboardShortcut value={shortcut} />
                  ) : runsInCloud || state ? (
                    <span className={`flex shrink-0 items-center gap-1 ${showActions ? 'group-hover:hidden' : ''}`}>
                      {runsInCloud && (
                        <span role="img" title="Jaz Cloud" aria-label="Cloud thread" className={`${SLOT_CLASS} text-ink-3`}>
                          <Cloud size={14} />
                        </span>
                      )}
                      <StateMark session={session} className={SLOT_CLASS} />
                    </span>
                  ) : null}
                  {showActions && (
                    <span className="hidden shrink-0 items-center gap-1 group-hover:flex max-sm:flex max-sm:gap-2.5">
                      <PinButton session={session} />
                      <ArchiveButton session={session} />
                    </span>
                  )}
                </>
              )}
            </>
          )}
        </Link>
      </HoverCard>
      {menu && !readOnlyCloud ? (
        <RowActionsMenu
          session={session}
          groupKey={groupKey}
          point={menu}
          onClose={() => setMenu(null)}
          onRename={startRename}
        />
      ) : null}
      {rename === 'modal' ? (
        <RenameDialog session={session} onClose={() => setRename(null)} />
      ) : null}
    </>
  )
}

// The leading slot doubles as a personal status mark: click to pick Done,
// In progress, Needs review, On hold or Blocked; empty rows reveal a faint
// circle on hover.
function MarkSlot({ session, mark }: { session: Session; mark: SessionMark | null }) {
  const [point, setPoint] = useState<{ x: number; y: number } | null>(null)
  const label = mark ? markLabel(mark) : 'Set status'
  const setMark = useSetSessionMark()
  const choose = (next: SessionMark | null) => {
    setPoint(null)
    setMark(session.id, next)
  }
  return (
    <>
      <button
        type="button"
        title={mark ? `${label} (click to change)` : 'Mark as done (Shift+click for more statuses)'}
        aria-label={mark ? `Status: ${label}` : 'Not done — click to mark as done'}
        onClick={(e) => {
          e.preventDefault()
          e.stopPropagation()
          if (!mark && !e.shiftKey) {
            setMark(session.id, 'done')
            return
          }
          const r = e.currentTarget.getBoundingClientRect()
          setPoint({ x: r.left, y: r.bottom + 4 })
        }}
        onContextMenu={(e) => {
          e.preventDefault()
          e.stopPropagation()
          const r = e.currentTarget.getBoundingClientRect()
          setPoint({ x: r.left, y: r.bottom + 4 })
        }}
        onPointerDown={(e) => e.stopPropagation()}
        className="grid size-[18px] shrink-0 cursor-pointer place-items-center rounded-full text-ink-3/45 transition-transform duration-150 hover:scale-110 hover:text-ink-2 active:scale-95"
      >
        {mark ? <MarkBadge mark={mark} /> : <Circle size={13} strokeWidth={1.75} />}
      </button>
      {point ? (
        // The menu portals out of the DOM but React still bubbles its clicks to the row's Link.
        <span
          className="contents"
          onClick={(e) => e.stopPropagation()}
          onContextMenu={(e) => e.stopPropagation()}
          onPointerDown={(e) => e.stopPropagation()}
        >
          <ContextMenu point={point} onClose={() => setPoint(null)}>
            <MarkMenuRows mark={mark} onChoose={choose} />
          </ContextMenu>
        </span>
      ) : null}
    </>
  )
}

// The mark choices, shared by the slot's own menu and the row's right-click menu.
function MarkMenuRows({ mark, onChoose }: { mark: SessionMark | null; onChoose: (mark: SessionMark | null) => void }) {
  return (
    <>
      {SESSION_MARKS.map((m) => (
        <MenuRow key={m.id} onClick={() => onChoose(m.id)}>
          <span className="flex items-center gap-2">
            <MarkBadge mark={m.id} />
            {m.label}
            {m.id === mark ? <span className="ml-auto pl-3 text-ink-3">✓</span> : null}
          </span>
        </MenuRow>
      ))}
      {mark ? (
        <MenuRow onClick={() => onChoose(null)}>
          <span className="flex items-center gap-2 text-ink-2">
            <Circle size={14} />
            Clear mark
          </span>
        </MenuRow>
      ) : null}
    </>
  )
}

function useRenameSession(session: Session) {
  const queryClient = useQueryClient()
  const mutation = useMutation({
    mutationFn: (title: string) => setSessionTitle(session.id, title),
    onSettled: () => invalidateSessionLists(queryClient, { session: session.id }),
  })
  return (title: string) => {
    const next = title.trim()
    if (next && next !== (session.title ?? '')) mutation.mutate(next)
  }
}

// Inline title editor that swaps in for the row label. Enter or blur commits,
// Escape reverts; a guard keeps Enter+blur from firing the mutation twice.
function RenameField({ session, onDone }: { session: Session; onDone: () => void }) {
  const [value, setValue] = useState(session.title ?? '')
  const settled = useRef(false)
  const rename = useRenameSession(session)

  const finish = (commit: boolean) => {
    if (settled.current) return
    settled.current = true
    if (commit) rename(value)
    onDone()
  }

  return (
    <input
      autoFocus
      value={value}
      placeholder="Name this chat"
      onChange={(e) => setValue(e.target.value)}
      onFocus={(e) => e.currentTarget.select()}
      onClick={(e) => {
        e.preventDefault()
        e.stopPropagation()
      }}
      onKeyDown={(e) => {
        e.stopPropagation()
        if (e.key === 'Enter') {
          e.preventDefault()
          finish(true)
        } else if (e.key === 'Escape') {
          e.preventDefault()
          finish(false)
        }
      }}
      onBlur={() => finish(true)}
      className="min-w-0 flex-1 select-text rounded bg-surface-1 px-1.5 py-0.5 text-[13px] text-ink outline-none ring-1 ring-primary"
    />
  )
}

// Touch-friendly rename: a dialog with an explicit Save/Cancel instead of the
// inline field's commit-on-blur, which is awkward with an on-screen keyboard.
function RenameDialog({ session, onClose }: { session: Session; onClose: () => void }) {
  const [value, setValue] = useState(session.title ?? '')
  const rename = useRenameSession(session)

  const save = () => {
    rename(value)
    onClose()
  }

  return (
    <Modal
      open
      onClose={onClose}
      title="Rename chat"
      size="sm"
      footer={
        <div className="flex w-full justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="primary" onClick={save}>
            Save
          </Button>
        </div>
      }
    >
      <Input
        autoFocus
        value={value}
        placeholder="Name this chat"
        onChange={(e) => setValue(e.target.value)}
        onFocus={(e) => e.currentTarget.select()}
        onKeyDown={(e) => {
          if (e.key === 'Enter') {
            e.preventDefault()
            save()
          }
        }}
      />
    </Modal>
  )
}

function usePinToggle(session: Session) {
  const queryClient = useQueryClient()
  const pinned = Boolean(session.pinned)
  const mutation = useMutation({
    mutationFn: () => setSessionPinned(session.id, !pinned),
    onSettled: () => invalidateSessionLists(queryClient),
  })
  return { pinned, toggle: () => mutation.mutate() }
}

// Archiving cascades to child threads, and so does restoring from the same root.
function useArchive(session: Session) {
  const queryClient = useQueryClient()
  const toast = useToast()
  const refresh = () => invalidateSessionLists(queryClient, { archived: true })
  // The row is gone by the time Undo is pressed, so it cannot rely on row state.
  const undo = () =>
    void setSessionArchived(session.id, false)
      .then(refresh)
      .catch((error: unknown) => {
        toast(error instanceof Error ? error.message : 'Could not restore the thread', 'danger')
      })
  const mutation = useMutation({
    mutationFn: () => setSessionArchived(session.id, true),
    onSuccess: () => {
      const notice = (
        <span className="flex items-center gap-3">
          Archived {sessionLabel(session)}
          <Button size="sm" variant="soft" onClick={undo}>
            Undo
          </Button>
        </span>
      )
      toast(notice)
    },
    onError: (error) => {
      toast(error instanceof Error ? error.message : 'Could not archive the thread', 'danger')
    },
    onSettled: refresh,
  })
  return () => mutation.mutate()
}

function PinButton({ session }: { session: Session }) {
  const { pinned, toggle } = usePinToggle(session)
  return (
    <button
      type="button"
      aria-label={pinned ? 'Unpin thread' : 'Pin thread'}
      aria-pressed={pinned}
      title={pinned ? 'Unpin thread' : 'Pin thread'}
      onClick={(e) => {
        e.preventDefault()
        e.stopPropagation()
        toggle()
      }}
      className={`${SLOT_CLASS} ${pinned ? 'text-primary' : 'text-ink-3'} cursor-pointer rounded transition-colors duration-150 hover:bg-surface-2 hover:text-ink max-sm:size-8`}
    >
      <Pin size={13} className={pinned ? 'fill-current' : ''} />
    </button>
  )
}

function ArchiveButton({ session }: { session: Session }) {
  const archive = useArchive(session)
  return (
    <button
      type="button"
      aria-label="Archive thread"
      title="Archive thread"
      onClick={(e) => {
        e.preventDefault()
        e.stopPropagation()
        archive()
      }}
      className={`${SLOT_CLASS} cursor-pointer rounded text-ink-3 transition-colors duration-150 hover:bg-surface-2 hover:text-ink max-sm:size-8`}
    >
      <Archive size={13} />
    </button>
  )
}

// Right-click / press-and-hold actions for a sidebar row. Pin/archive cascade to
// child threads; rename hands back to the row's inline editor or touch dialog.
function RowActionsMenu({
  session,
  groupKey,
  point,
  onClose,
  onRename,
}: {
  session: Session
  groupKey?: string
  point: { x: number; y: number }
  onClose: () => void
  onRename: () => void
}) {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const pathname = useLocation({ select: (loc) => loc.pathname })
  const toast = useToast()
  const isCloud = session.backend === 'cloud'
  const projects = useQuery(projectsQuery)
  const { pinned, toggle: togglePin } = usePinToggle(session)
  const archive = useArchive(session)
  const move = useMoveThread()
  const mark = useSessionMark(session)
  const setMark = useSetSessionMark()

  const remove = useMutation({
    mutationFn: () => deleteSession(session.id),
    onSuccess: () => {
      discardThreadDrafts(session.id)
      invalidateSessionLists(queryClient)
      toast('Deleted chat')
      if (pathname === `/sessions/${session.id}`) {
        void navigate({ to: '/new' })
      }
    },
    onError: (error) => {
      toast(error instanceof Error ? error.message : 'Could not delete chat', 'danger')
    },
  })

  const run = (fn: () => void) => {
    onClose()
    fn()
  }

  const targets = (projects.data ?? []).filter((project) => project.id !== session.space_id && project.id !== groupKey)

  return (
    <ContextMenu point={point} onClose={onClose}>
      <MenuRow onClick={() => run(onRename)}>
        <span className="flex items-center gap-2">
          <Pencil size={13} />
          Rename
        </span>
      </MenuRow>
      <MenuRow onClick={() => run(togglePin)}>
        <span className="flex items-center gap-2">
          <Pin size={13} className={pinned ? 'fill-current' : ''} />
          {pinned ? 'Unpin' : 'Pin'}
        </span>
      </MenuRow>
      <MenuRow onClick={() => run(archive)}>
        <span className="flex items-center gap-2">
          <Archive size={13} />
          Archive
        </span>
      </MenuRow>
      {isCloud ? null : (
        <SnoozeMenuRows
          session={session}
          title={sessionLabel(session)}
          stays={session.status === 'running' || Boolean(session.unread) || pathname === `/sessions/${session.id}`}
          onClose={onClose}
        />
      )}
      {canMark(session) ? (
        <div className="my-1 border-t border-border/60 pt-1">
          <p className="px-2.5 py-1 text-[11px] font-medium text-ink-3">Mark as</p>
          <MarkMenuRows mark={mark} onChoose={(next) => run(() => setMark(session.id, next))} />
        </div>
      ) : null}
      {targets.length > 0 || session.space_id ? (
        <div className="my-1 border-t border-border/60 pt-1">
          <p className="px-2.5 py-1 text-[11px] font-medium text-ink-3">Move to project</p>
          {session.space_id ? (
            <MenuRow onClick={() => run(() => move({ session, spaceId: '' }))}>
              <span className="flex items-center gap-2">
                <FolderMinus size={13} />
                Remove from project
              </span>
            </MenuRow>
          ) : null}
          {targets.map((project) => (
            <MenuRow key={project.id} onClick={() => run(() => move({ session, spaceId: project.id }))}>
              <span className="flex items-center gap-2 truncate">
                <Folder size={13} className="shrink-0" />
                <span className="truncate">{project.name}</span>
              </span>
            </MenuRow>
          ))}
        </div>
      ) : null}
      {isCloud ? (
        <div className="mt-1 border-t border-border/60 pt-1">
          <MenuRow onClick={() => run(() => remove.mutate())}>
            <span className="flex items-center gap-2 text-danger">
              <Trash2 size={13} />
              Delete
            </span>
          </MenuRow>
        </div>
      ) : null}
    </ContextMenu>
  )
}
