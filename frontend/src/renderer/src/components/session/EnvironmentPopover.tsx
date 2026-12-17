import { type ReactNode, type RefObject, useEffect, useMemo, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Brain, ChevronRight, FileText, Folder, GitBranch, ListTree } from 'lucide-react'
import type { FileReference } from '@shared/fileReader'
import { IconButton } from '@/components/ui/IconButton'
import { Popover } from '@/components/ui/Popover'
import { threadPanelItems } from '@/components/session/threadPanelItems'
import { appsQuery } from '@/lib/api/apps'
import { isCloudApiSession } from '@/lib/api/client'
import { mcpServersQuery } from '@/lib/api/mcp'
import { sessionActivityQuery, sessionRepoQuery } from '@/lib/api/sessions'
import { sessionRepoChangesQuery } from '@/lib/api/threadRepo'
import type { ChatMessage, Session, SessionEvent } from '@/lib/api/types'
import type { NewSidePanelTab } from '@/lib/sidePanelTabs'
import { writeClipboard } from '@/lib/clipboard'
import { environmentRows } from '@/lib/environmentRows'

const rowClass = 'flex h-8 w-full items-center gap-2 rounded-lg px-2 text-left text-[13px] text-ink-2'
const clickable = 'cursor-pointer transition-colors duration-150 hover:bg-surface-2 hover:text-ink'

function Row({ icon, label, hint, title, onClick, chevron }: {
  icon?: ReactNode
  label: ReactNode
  hint?: ReactNode
  title?: string
  onClick?: () => void
  chevron?: boolean
}) {
  const content = <>
    {icon ? <span className="grid size-4 shrink-0 place-items-center text-ink-3">{icon}</span> : null}
    <span className="min-w-0 flex-1 truncate">{label}</span>
    {hint ? <span className="shrink-0 truncate text-ink-3">{hint}</span> : null}
    {chevron ? <ChevronRight size={13} className="shrink-0 text-ink-3" /> : null}
  </>
  return onClick
    ? <button type="button" role="menuitem" title={title} onClick={onClick} className={`${rowClass} ${clickable}`}>{content}</button>
    : <div role="menuitem" aria-disabled="true" title={title} className={rowClass}>{content}</div>
}

const Divider = () => <div role="separator" className="my-1 h-px bg-border" />
const Heading = ({ children }: { children: ReactNode }) => <div className="px-2 pb-0.5 pt-1 text-[11px] font-medium uppercase tracking-wide text-ink-3">{children}</div>

export function EnvironmentPopover({ session, transcript, onOpenDiff, onAddTab, onOpenFile }: {
  session: Session
  // Read from a ref so streaming updates don't rebuild the titlebar; outputs are computed when the popover opens.
  transcript?: RefObject<{ messages?: ChatMessage[]; events?: SessionEvent[] }>
  onOpenDiff: (repo: string) => void
  onAddTab: (tab: NewSidePanelTab) => void
  onOpenFile: (file: FileReference) => void
}) {
  const [open, setOpen] = useState(false)
  const [copied, setCopied] = useState(false)
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  const navigate = useNavigate()
  useEffect(() => () => clearTimeout(timer.current), [])
  const cloud = isCloudApiSession() || session.backend === 'cloud'
  const cwd = session.runtime_ref?.cwd
  const local = open && !cloud && Boolean(cwd)
  const { messages, events } = transcript?.current ?? {}
  const hasOutputs = Boolean(messages && events)

  const activity = useQuery({ ...sessionActivityQuery(session.id), enabled: open && !cloud, refetchInterval: false })
  const servers = useQuery({ ...mcpServersQuery, enabled: open, refetchInterval: false })
  const repo = useQuery({ ...sessionRepoQuery(session.id), enabled: local, refetchInterval: false })
  const branch = repo.data?.branch || undefined
  const changes = useQuery({ ...sessionRepoChangesQuery(session.id), enabled: local && Boolean(branch) })
  const apps = useQuery({ ...appsQuery({ scope: 'mine', sourceThreadId: session.id }), enabled: open && hasOutputs })
  const panelItems = useMemo(
    () => open && messages && events ? threadPanelItems({ session, messages, events, apps: apps.data }) : [],
    // eslint-disable-next-line react-hooks/exhaustive-deps -- snapshot taken on open, by design
    [open, session, apps.data],
  )

  const model = environmentRows({
    cloud,
    cwd,
    additionalDirectories: session.runtime_ref?.additional_directories,
    branch,
    contextFiles: activity.data?.context_files ?? [],
    servers: servers.data?.servers,
    outputs: panelItems,
    changes: changes.data?.files,
  })
  const close = () => setOpen(false)
  const copyBranch = async (name: string) => {
    if (!(await writeClipboard(name))) return
    clearTimeout(timer.current)
    setCopied(true)
    timer.current = setTimeout(() => setCopied(false), 1500)
  }
  const openConnectors = () => {
    close()
    void navigate({ to: '.', search: (prev: Record<string, unknown>) => ({ ...prev, settings: 'mcp' }) } as never)
  }
  const outputById = new Map(panelItems.map((item) => [item.id, item.tab]))

  return (
    <Popover open={open} onClose={close} placement="below" align="end" trigger={
      <IconButton size="sm" aria-label="Environment" title="Environment" aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen((value) => !value)}>
        <ListTree size={15} />
      </IconButton>
    }>
      <div role="menu" aria-label="Environment" className="w-[320px] max-w-[calc(100vw-32px)]">
        {model.rows.length ? <>
          <Heading>Environment</Heading>
          {model.rows.map((row) => {
            switch (row.kind) {
              case 'folder': return <Row key={row.key} icon={<Folder size={14} />} label={row.label} title={row.title} />
              case 'branch': return <Row key={row.key} icon={<GitBranch size={14} />} label={row.label} title="Copy branch name" hint={copied ? 'Copied' : undefined} onClick={() => void copyBranch(row.label)} />
              case 'instructions': return <Row key={row.key} icon={<FileText size={14} />} label={row.label} hint={row.hint} title={row.title} />
              case 'memory': return <Row key={row.key} icon={<Brain size={14} />} label={row.label} hint={row.hint} title={row.title} />
            }
          })}
          <Divider />
        </> : null}
        {model.connectors ? <>
          <Row label="Connectors" hint={model.connectors.summary} chevron onClick={openConnectors} />
          <Divider />
        </> : null}
        {model.outputs.items.length ? <>
          <Heading>Outputs</Heading>
          {model.outputs.items.map((item) => <Row key={item.id} label={item.label} title={item.label} onClick={() => {
            const tab = outputById.get(item.id)
            if (!tab) return
            close()
            if (tab.kind === 'file') onOpenFile(tab.file)
            else onAddTab(tab)
          }} />)}
          {model.outputs.more > 0 ? <div className="px-2 py-1 text-[12px] text-ink-3">+{model.outputs.more} more</div> : null}
          <Divider />
        </> : null}
        {model.changes ? <Row label="Changes" onClick={() => {
          close()
          onOpenDiff('')
        }} hint={<span className="tabular-nums"><span className="text-ok">+{model.changes.added}</span> <span className="text-danger">{'−'}{model.changes.deleted}</span></span>} /> : null}
      </div>
    </Popover>
  )
}
