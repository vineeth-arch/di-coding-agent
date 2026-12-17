import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { ChevronRight, Copy, Download } from 'lucide-react'
import { isCloudApiSession } from '@/lib/api/client'
import { fetchDIHandoffMarkdown } from '@/lib/api/dicoding'
import { fetchSessionMarkdown, sessionActivityQuery, type SessionActivityFile, type SessionActivityPlan, type SessionActivityUse, type SessionContextFile } from '@/lib/api/sessions'
import type { Session } from '@/lib/api/types'
import { useRefetchAfterWork } from '@/lib/hooks/useRefetchAfterWork'
import { useToast } from '@/components/ui/toast'
import { MessageMarkdown } from '@/components/session/MessageMarkdown'
import { OverviewDisclosureSection } from '@/components/session/OverviewRuns'
import { copyText, overviewText, saveMarkdown, splitPath, splitPlugins } from '@/components/session/overviewCopy'

const TOOL_LIMIT = 12
const PREVIEW_LINES = 200
const btn =
  'inline-flex h-7 shrink-0 cursor-pointer items-center gap-1 rounded-control px-2 text-[12px] text-ink-2 transition-colors duration-150 hover:bg-surface-2 hover:text-ink disabled:cursor-default disabled:opacity-50 pointer-coarse:h-9 pointer-coarse:px-3'
const muted = 'mt-2 text-[12px] text-ink-3'

function useToggle(initial = false) {
  const [open, setOpen] = useState(initial)
  return [open, () => setOpen((v) => !v)] as const
}

export function OverviewActivity({ session, working, onOpenFile }: { session: Session; working: boolean; onOpenFile?: (path: string) => void }) {
  const cloud = session.backend === 'cloud' || isCloudApiSession()
  const { data, error, isPending, refetch } = useQuery({ ...sessionActivityQuery(session.id), enabled: !cloud })
  useRefetchAfterWork(working, refetch)
  if (cloud) return null
  const plans = data ? [...(data.plans ?? [])].sort((a, b) => b.created_at.localeCompare(a.created_at)) : []
  const { connectors, skills } = splitPlugins(data?.plugins)
  // Handoff never waits on activity: when a thread is broken, activity may be too.
  return (
    <>
      {isPending || error || !data ? (
        <p className="rounded-xl border border-border/60 bg-surface px-4 py-3 text-[12px] text-ink-3">
          {error ? overviewText.activityError : overviewText.loading}
        </p>
      ) : (
        <>
          <UsesSection title={overviewText.connectors} uses={connectors} />
          <ContextFilesSection context={data.context_files ?? []} read={data.files_read ?? []} onOpen={onOpenFile} canOpen={insideRoots(session)} />
          <UsesSection title={overviewText.skills} uses={skills} />
          <ToolsSection uses={data.tools ?? []} />
          <PlansSection plans={plans} compacted={data.plans_compacted} />
        </>
      )}
      <HandoffSection session={session} working={working} stopped={data?.stopped_reason} plan={plans[0]?.markdown} />
    </>
  )
}

function HandoffSection({ session, working, stopped, plan }: { session: Session; working: boolean; stopped?: string; plan?: string }) {
  const toast = useToast()
  const [userOpen, setUserOpen] = useState<boolean | null>(null)
  const open = userOpen ?? Boolean(stopped)
  const query = { enabled: open, staleTime: 10_000 }
  const base = useQuery({ queryKey: ['session-handoff', session.id], queryFn: () => fetchDIHandoffMarkdown(session.id), ...query })
  const full = useQuery({ queryKey: ['session-markdown', session.id], queryFn: () => fetchSessionMarkdown(session.id), ...query })
  useRefetchAfterWork(working && open, base.refetch)
  useRefetchAfterWork(working && open, full.refetch)
  const withPlan = (t: string) => t + (plan ? `\n\n## Current plan\n\n${plan}` : '')
  const handoff = base.data == null ? undefined : withPlan(base.data)
  const need = (t: string | undefined) => {
    if (t == null) throw new Error('empty')
    return t
  }
  const loadHandoff = async () => withPlan(need((await base.refetch()).data))
  const loadFull = async () => need((await full.refetch()).data)
  const rows = [
    { label: 'Handoff for next model', text: handoff, load: loadHandoff, file: `${session.title || 'thread'}-handoff` },
    { label: 'Full session', text: full.data, load: loadFull, file: session.title || 'thread' },
  ]
  return (
    <OverviewDisclosureSection title="Handoff & export" open={open} onToggle={() => setUserOpen(!open)}>
      {stopped ? <p className="mt-2 text-[12px] text-ink-2">Model stopped ({stopped}). Copy the handoff into the next model.</p> : null}
      <ul className="mt-1.5 flex flex-col">
        {rows.map((row) => (
          <li key={row.label} className="flex min-h-8 items-center justify-between gap-2 px-2">
            <span className="min-w-0 truncate text-[13px] text-ink-2">{row.label}</span>
            <span className="flex shrink-0 gap-0.5">
              <button
                type="button"
                aria-label={`Copy ${row.label}`}
                className={btn}
                onClick={() => void copyText(row.text, row.load).then((ok) => (ok ? toast('Copied') : toast('Copy failed — use Save .md', 'danger')))}
              >
                <Copy size={12} aria-hidden /> Copy
              </button>
              <button
                type="button"
                aria-label={`Save ${row.label} as .md`}
                className={btn}
                onClick={() =>
                  row.text != null
                    ? saveMarkdown(row.file, row.text)
                    : void row.load().then((t) => saveMarkdown(row.file, t), () => toast('Save failed', 'danger'))
                }
              >
                <Download size={12} aria-hidden /> Save .md
              </button>
            </span>
          </li>
        ))}
      </ul>
      {open && (base.isPending || full.isPending) ? <p className={muted}>Loading…</p> : null}
      {open && (base.error || full.error) ? <p className={muted}>Couldn’t load export text.</p> : null}
      {handoff ? <HandoffPreview text={handoff} /> : null}
    </OverviewDisclosureSection>
  )
}

function HandoffPreview({ text }: { text: string }) {
  const [open, toggle] = useToggle()
  const preview = useMemo(() => (open ? text.split('\n').slice(0, PREVIEW_LINES).join('\n') : ''), [open, text])
  return (
    <div className="mt-1 px-2">
      <button type="button" aria-expanded={open} onClick={toggle} className="flex cursor-pointer items-center gap-1 text-[12px] text-ink-3 hover:text-ink">
        <ChevronRight size={12} className={`transition-transform duration-150 ${open ? 'rotate-90' : ''}`} aria-hidden /> Preview handoff
      </button>
      {open ? (
        <pre className="mt-1.5 max-h-48 overflow-auto rounded-control border border-border bg-surface-2 p-2 font-mono text-[11px] leading-snug whitespace-pre-wrap text-ink-2">{preview}</pre>
      ) : null}
    </div>
  )
}

type Plan = SessionActivityPlan

function PlansSection({ plans, compacted }: { plans: Plan[]; compacted?: boolean }) {
  const [open, toggle] = useToggle()
  return (
    <OverviewDisclosureSection title="Plans" meta={plans.length || undefined} open={open} onToggle={toggle}>
      {plans.length ? (
        <ul className="mt-2 flex flex-col">{plans.map((p) => <PlanRow key={p.id} plan={p} />)}</ul>
      ) : (
        <p className={muted}>No plans yet</p>
      )}
      {compacted ? <p className={muted}>Older plans were compacted</p> : null}
    </OverviewDisclosureSection>
  )
}

function PlanRow({ plan }: { plan: Plan }) {
  const toast = useToast()
  const [open, toggle] = useToggle()
  return (
    <li className="min-w-0">
      <button
        type="button"
        aria-expanded={open}
        onClick={toggle}
        className="flex min-h-8 w-full cursor-pointer items-center gap-2 rounded-md px-2 text-left transition-colors duration-150 hover:bg-surface-2"
      >
        <ChevronRight size={12} className={`shrink-0 text-ink-3 transition-transform duration-150 ${open ? 'rotate-90' : ''}`} aria-hidden />
        <span className="min-w-0 flex-1 truncate text-[13px] text-ink-2">{plan.title}</span>
        {plan.total > 0 ? <span className="shrink-0 font-mono text-[11px] tabular-nums text-ink-3">{plan.done}/{plan.total}</span> : null}
      </button>
      {open ? (
        <div className="px-2 pb-2">
          <div className="max-h-72 overflow-auto text-[13px]"><MessageMarkdown text={plan.markdown} /></div>
          <button
            type="button"
            aria-label={`Copy plan ${plan.title}`}
            className={btn}
            onClick={() => void copyText(plan.markdown, async () => plan.markdown).then((ok) => (ok ? toast('Copied') : toast('Copy failed — use Save .md', 'danger')))}
          >
            <Copy size={12} aria-hidden /> Copy
          </button>
        </div>
      ) : null}
    </li>
  )
}

function UsesSection({ title, uses }: { title: string; uses: SessionActivityUse[] }) {
  const [open, toggle] = useToggle(true)
  return (
    <OverviewDisclosureSection title={title} meta={uses.length} open={open} onToggle={toggle}>
      {uses.length ? (
        <ul className="mt-2 flex flex-col">
          {uses.map((u) => (
            <li key={u.name} className="flex min-h-7 items-center justify-between gap-2 text-[13px]">
              <span className="min-w-0 truncate text-ink-2">{u.name}</span>
              <span className="shrink-0 font-mono text-[11px] tabular-nums text-ink-3">{u.count}</span>
            </li>
          ))}
        </ul>
      ) : (
        <p className={muted}>{overviewText.none}</p>
      )}
    </OverviewDisclosureSection>
  )
}

function FileRow({ path, tag, count, onOpen }: { path: string; tag?: string; count?: number; onOpen?: (path: string) => void }) {
  const { base, dir } = splitPath(path)
  const body = (
    <>
      <span className="min-w-0 truncate text-ink-2">
        {base}
        {dir ? <span className="ml-2 text-[11px] text-ink-3">{dir}</span> : null}
      </span>
      {tag ? <span className="ml-auto shrink-0 text-[11px] text-primary">{tag}</span> : null}
      {count != null ? <span className="ml-auto shrink-0 font-mono text-[11px] tabular-nums text-ink-3">{count}</span> : null}
    </>
  )
  return (
    <li title={path} className="text-[13px]">
      {onOpen ? (
        <button type="button" onClick={() => onOpen(path)} className="-mx-2 flex min-h-7 w-[calc(100%+1rem)] cursor-pointer items-baseline gap-2 rounded-md px-2 text-left transition-colors duration-150 hover:bg-surface-2">
          {body}
        </button>
      ) : (
        <div className="flex min-h-7 items-baseline gap-2">{body}</div>
      )}
    </li>
  )
}

// Backend caps files_read at this many entries (threads.maxFilesRead).
const MAX_FILES_READ = 200

// The file reader only serves paths inside the session's working dirs; other rows stay plain text.
function insideRoots(session: Session): (path: string) => boolean {
  const ref = session.runtime_ref
  const roots = [ref?.cwd, ...(ref?.additional_directories ?? []).map((d) => d.cwd)]
    .filter((r): r is string => Boolean(r))
    .map((r) => (r.endsWith('/') ? r : `${r}/`))
  return (path) => roots.some((root) => path.startsWith(root))
}

function ContextFilesSection({ context, read, onOpen, canOpen }: { context: SessionContextFile[]; read: SessionActivityFile[]; onOpen?: (path: string) => void; canOpen: (path: string) => boolean }) {
  const [open, toggle] = useToggle(true)
  return (
    <OverviewDisclosureSection title={overviewText.contextFiles} meta={context.length} open={open} onToggle={toggle}>
      {context.length ? (
        <ul className="mt-2 flex flex-col">
          {context.map((f) => <FileRow key={f.path} path={f.path} tag={overviewText.auto} onOpen={canOpen(f.path) ? onOpen : undefined} />)}
        </ul>
      ) : null}
      <div className="mt-2 flex items-center justify-between gap-2 text-[12px] font-medium text-ink-3">
        <span>{overviewText.filesRead}</span>
        <span className="tabular-nums">{read.length >= MAX_FILES_READ ? `${MAX_FILES_READ}+` : read.length}</span>
      </div>
      {read.length ? (
        <ul className="mt-1 flex flex-col">
          {read.map((f) => <FileRow key={f.path} path={f.path} count={f.count} onOpen={canOpen(f.path) ? onOpen : undefined} />)}
        </ul>
      ) : (
        <p className="mt-1 text-[12px] text-ink-3">{overviewText.none}</p>
      )}
    </OverviewDisclosureSection>
  )
}

function ToolsSection({ uses }: { uses: SessionActivityUse[] }) {
  const [open, toggle] = useToggle()
  const [all, toggleAll] = useToggle()
  const shown = all ? uses : uses.slice(0, TOOL_LIMIT)
  return (
    <OverviewDisclosureSection title="Tools used" meta={uses.length || undefined} open={open} onToggle={toggle}>
      {uses.length ? (
        <>
          <ul className="mt-2 flex flex-col">
            {shown.map((u) => (
              <li key={u.name} className="flex min-h-7 items-center justify-between gap-2 px-2 text-[13px]">
                <span className="min-w-0 truncate text-ink-2">{u.name}</span>
                <span className="flex shrink-0 items-center gap-2 font-mono text-[11px] tabular-nums">
                  {u.failed ? <span className="text-danger">{u.failed} failed</span> : null}
                  <span className="text-ink-3">×{u.count}</span>
                </span>
              </li>
            ))}
          </ul>
          {uses.length > TOOL_LIMIT ? (
            <button type="button" aria-expanded={all} onClick={toggleAll} className={`${btn} mt-1`}>
              {all ? 'Show less' : `Show all (${uses.length})`}
            </button>
          ) : null}
        </>
      ) : (
        <p className={muted}>No tools used</p>
      )}
    </OverviewDisclosureSection>
  )
}
