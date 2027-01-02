import { type ReactNode, useMemo, useRef, useState } from 'react'
import { Circle, Network, PanelsTopLeft } from 'lucide-react'
import { ComparisonLink } from '@/components/compare/ComparisonLink'
import { IconButton } from '@/components/ui/IconButton'
import { MenuRow, Popover } from '@/components/ui/Popover'
import { SidePanelControl } from '@/components/session/SidePanelControl'
import type { useSidePanelState } from '@/components/session/SidePanelState'
import { SidePanelTabs } from '@/components/session/SidePanelTabs'
import { EnvironmentPopover } from '@/components/session/EnvironmentPopover'
import { TokenStats } from '@/components/session/TokenStats'
import { CloudThreadControls } from '@/components/session/CloudThreadControls'
import { ThreadShareButton } from '@/components/share/ThreadShareButton'
import { ThreadModelPicker } from '@/components/session/ThreadModelPicker'
import { canMark, MarkBadge, markLabel, SESSION_MARKS, useSessionMark, useSetSessionMark } from '@/components/sidebar/sessionMarks'
import { SupervisedLabel } from '@/components/session/ToolPermissionCard'
import type { ChatMessage, PluginView, Session, SessionEvent } from '@/lib/api/types'
import { useTitlebarActions, useTitlebarSlot } from '@/lib/titlebar'

// An owner's titlebar identity, given whether the Overview panel is open and how to toggle it.
export type TitlebarHeader = (details: { open: boolean; onToggle: () => void }) => ReactNode

export function SessionTitlebar({ session, isMobile, panel, sideChatAvailable, header, overviewLabel, pluginViews, swarmAvailable, running, messages, events }: {
  session: Session
  isMobile: boolean
  panel: ReturnType<typeof useSidePanelState>
  sideChatAvailable: boolean
  header?: TitlebarHeader
  overviewLabel?: string
  pluginViews?: PluginView[]
  swarmAvailable?: boolean
  running?: boolean
  // Thread content for the Environment popover's Outputs; hidden when absent.
  messages?: ChatMessage[]
  events?: SessionEvent[]
}) {
  const transcript = useRef({ messages, events })
  transcript.current = { messages, events }
  const { open, mode, tabs, activeTab, selectTab, reorderTabs, closeTab, addTab, openDiff, openView, openFile, duplicateTab, toggleMode } = panel
  const activeId = activeTab?.id
  const [viewsOpen, setViewsOpen] = useState(false)
  const openOverview = useMemo(
    () => () => {
      if (!open || mode !== 'overview') toggleMode('overview')
    },
    [mode, open, toggleMode],
  )
  const slot = useMemo(() => header ? header({ open: open && mode === 'overview', onToggle: () => toggleMode('overview') }) : <>
    <ThreadModelPicker key={session.id} session={session} running={Boolean(running)} />
    <TokenStats session={session} />
    {canMark(session) ? <ThreadMarkPill session={session} /> : null}
    {session.backend === 'cloud' ? null : <ComparisonLink sessionId={session.id} />}
    <CloudThreadControls session={session} onOpenDiff={openDiff} onOpenOverview={openOverview} />
  </>, [header, open, mode, toggleMode, openDiff, openOverview, session, running])
  useTitlebarSlot(slot)
  // On desktop the open panel's own header carries its tabs and controls.
  const actions = useMemo(() => {
    const views = pluginViews?.length ? <Popover open={viewsOpen} onClose={() => setViewsOpen(false)} placement="below" align="end" trigger={
      <button type="button" aria-label="Plugin views" title="Plugin views" aria-expanded={viewsOpen} onClick={() => setViewsOpen((value) => !value)} className="grid h-7 w-7 shrink-0 place-items-center rounded-lg text-ink-2 hover:bg-surface hover:text-ink"><PanelsTopLeft size={14} /></button>
    }><div role="menu">{pluginViews.map((view) => <button key={`${view.reference}:${view.file}`} type="button" role="menuitem" className="block w-full rounded-lg px-3 py-2 text-left text-sm text-ink hover:bg-surface-2" onClick={() => {
      openView({ kind: 'plugin-view', view })
      setViewsOpen(false)
    }}>{view.title}</button>)}</div></Popover> : null
    const swarm = swarmAvailable ? <IconButton size="sm" aria-label="Swarm overview" title="Swarm overview" aria-pressed={open && mode === 'tabs' && activeId === 'swarm'} onClick={() => addTab('swarm')}><Network size={15} /></IconButton> : null
    const share = <ThreadShareButton id={session.id} ownerUserId={session.owner_user_id} changedAt={session.updated_at} />
    const supervised = session.supervised ? <SupervisedLabel /> : null
    const environment = <EnvironmentPopover session={session} transcript={transcript} onOpenDiff={openDiff} onAddTab={addTab} onOpenFile={openFile} />
    const control = <SidePanelControl open={open} mode={mode} overviewLabel={overviewLabel} onToggle={toggleMode} />
    if (!isMobile) {
      return <div className="flex items-center gap-1">{supervised}{environment}{share}{views}{swarm}{open ? null : control}</div>
    }
    return (
      <div className="flex min-w-0 items-center gap-1" style={{ width: open && mode === 'tabs' ? '100%' : undefined }}>
        {open && mode === 'tabs' ? <SidePanelTabs
          tabs={tabs}
          activeId={activeId}
          sideChatAvailable={sideChatAvailable}
          onSelect={selectTab}
          onReorder={reorderTabs}
          onClose={closeTab}
          onAdd={addTab}
          onDuplicate={duplicateTab}
        /> : null}
        {supervised}
        {environment}
        {share}
        {views}
        {swarm}
        {control}
      </div>
    )
  }, [session, openFile, openDiff, pluginViews, swarmAvailable, viewsOpen, openView, open, mode, isMobile, tabs, activeId, sideChatAvailable, overviewLabel, selectTab, reorderTabs, closeTab, addTab, duplicateTab, toggleMode])
  useTitlebarActions(actions)
  return null
}

function ThreadMarkPill({ session }: { session: Session }) {
  const [menuOpen, setMenuOpen] = useState(false)
  const mark = useSessionMark(session)
  const setMark = useSetSessionMark()
  const label = mark ? markLabel(mark) : 'Not done'
  return (
    <Popover
      open={menuOpen}
      onClose={() => setMenuOpen(false)}
      placement="below"
      align="start"
      trigger={
        <button
          type="button"
          title={mark ? `${label} (click to change)` : 'Not done — click to mark as done (Shift+click for menu)'}
          aria-label={`Thread status: ${label}`}
          onClick={(e) => {
            if (!mark && !e.shiftKey) {
              setMark(session.id, 'done')
              return
            }
            setMenuOpen((v) => !v)
          }}
          onContextMenu={(e) => {
            e.preventDefault()
            setMenuOpen(true)
          }}
          className="inline-flex h-6 shrink-0 items-center gap-1.5 rounded-full border border-border bg-surface px-2 text-[11px] font-medium text-ink-2 transition-colors hover:bg-surface-2 hover:text-ink"
        >
          {mark ? <MarkBadge mark={mark} /> : <Circle size={12} strokeWidth={1.75} className="text-ink-3" />}
          <span>{label}</span>
        </button>
      }
    >
      <div role="menu" className="min-w-[156px] p-1">
        {SESSION_MARKS.map((m) => (
          <MenuRow
            key={m.id}
            selected={mark === m.id}
            onClick={() => {
              setMenuOpen(false)
              setMark(session.id, mark === m.id ? null : m.id)
            }}
          >
            <MarkBadge mark={m.id} />
            <span className="flex-1">{m.label}</span>
          </MenuRow>
        ))}
        {mark ? (
          <MenuRow
            onClick={() => {
              setMenuOpen(false)
              setMark(session.id, null)
            }}
          >
            Clear status
          </MenuRow>
        ) : null}
      </div>
    </Popover>
  )
}
