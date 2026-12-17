import { Link } from '@tanstack/react-router'
import {
  Ban,
  CheckCircle2,
  ChevronRight,
  CircleAlert,
  LoaderCircle,
  type LucideIcon,
} from 'lucide-react'
import { AnimatePresence, motion, useReducedMotion } from 'motion/react'
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { agentLabel } from '@/lib/agentLabel'
import { formatModelLabel } from '@/lib/modelSuggestion'
import type { ProviderSubagentStatus } from '@/lib/api/types'
import { looksLikeOpaqueToolID, type ProviderSubagentView, subagentStatus } from '@/lib/providerSubagents'
import type { SpawnedThreadView } from '@/lib/spawnedThreads'
import { entriesProgress, type PlanProgress, useThreadProgress } from '@/lib/threadProgress'
import {
  avatarColor,
  avatarPixels,
  formatElapsed,
  groupSubagents,
  stepsOmitted,
  subagentElapsedMs,
  totalSteps,
  wallClockMs,
} from '@/lib/subagentPanel'

const AUTO_EXPAND_LIMIT = 12

type ThreadStatus = 'running' | 'idle' | 'failed' | 'cancelled'
type RunStatus = { label: string; className: string; Icon: LucideIcon; spin?: boolean }

const SUBAGENT_STATUS: Record<ProviderSubagentStatus, RunStatus> = {
  running: { label: 'working', className: 'text-ok', Icon: LoaderCircle, spin: true },
  completed: { label: 'completed', className: 'text-ok', Icon: CheckCircle2 },
  failed: { label: 'failed', className: 'text-danger', Icon: CircleAlert },
  cancelled: { label: 'cancelled', className: 'text-ink-3', Icon: Ban },
}

const THREAD_STATUS: Record<ThreadStatus, RunStatus> = {
  running: { label: 'running', className: 'text-running', Icon: LoaderCircle, spin: true },
  idle: { label: 'idle', className: 'text-primary', Icon: CheckCircle2 },
  failed: { label: 'failed', className: 'text-danger', Icon: CircleAlert },
  cancelled: { label: 'cancelled', className: 'text-ink-3', Icon: Ban },
}

export function OverviewRuns({
  threads,
  subagents,
}: {
  threads: SpawnedThreadView[]
  subagents: ProviderSubagentView[]
}) {
  return (
    <>
      {threads.length ? <ThreadsSection threads={threads} /> : null}
      {subagents.length ? <SubagentsSection subagents={subagents} /> : null}
    </>
  )
}

export function SectionHeader({ children }: { children: ReactNode }) {
  return <p className="text-[11px] font-medium tracking-wide text-ink-3 uppercase">{children}</p>
}

export function OverviewDisclosureSection({
  title,
  meta,
  open,
  onToggle,
  children,
}: {
  title: ReactNode
  meta?: ReactNode
  open: boolean
  onToggle: () => void
  children: ReactNode
}) {
  const reduceMotion = useReducedMotion()
  return (
    <section className="rounded-xl border border-border/60 bg-surface px-4 py-3">
      <button
        type="button"
        aria-expanded={open}
        onClick={onToggle}
        className="flex w-full cursor-pointer items-center gap-2 rounded-md text-left"
      >
        <ChevronRight
          size={13}
          className={`shrink-0 text-ink-3 ${reduceMotion ? '' : 'transition-transform duration-200 ease-out'} ${open ? 'rotate-90' : ''}`}
          aria-hidden
        />
        <span className="min-w-0 flex-1 truncate text-[13px] font-semibold text-ink">{title}</span>
        {meta ? <span className="shrink-0 text-[12px] tabular-nums text-ink-3">{meta}</span> : null}
      </button>
      <AnimatePresence initial={false}>
        {open ? (
          <motion.div
            initial={reduceMotion ? { opacity: 0 } : { height: 0, opacity: 0, y: -2 }}
            animate={reduceMotion ? { opacity: 1 } : { height: 'auto', opacity: 1, y: 0 }}
            exit={reduceMotion ? { opacity: 0 } : { height: 0, opacity: 0, y: -2 }}
            transition={reduceMotion ? { duration: 0.12 } : { duration: 0.18, ease: 'easeOut' }}
            className="overflow-hidden"
          >
            {children}
          </motion.div>
        ) : null}
      </AnimatePresence>
    </section>
  )
}

function ThreadsSection({ threads }: { threads: SpawnedThreadView[] }) {
  const [open, setOpen] = useState(threads.length <= AUTO_EXPAND_LIMIT)
  return (
    <OverviewDisclosureSection
      title="Threads"
      meta={threads.length}
      open={open}
      onToggle={() => setOpen((value) => !value)}
    >
      <OverallProgress
        className="mt-2"
        states={threads.map((thread) => {
          const state = threadStatus(thread.state)
          return state === 'idle' ? 'completed' : state
        })}
      />
      <ul className="mt-2 flex flex-col">
        {threads.map((thread) => (
          <ThreadRow key={thread.key} thread={thread} />
        ))}
      </ul>
    </OverviewDisclosureSection>
  )
}

function ThreadRow({ thread }: { thread: SpawnedThreadView }) {
  const state = threadStatus(thread.state)
  const status = THREAD_STATUS[state]
  const title = firstText(thread.title, thread.slug) || 'Thread'
  const detail = threadDetail(thread)
  const progress = useThreadProgress(thread.id, state === 'running')
  return (
    <li className="min-w-0 rounded-md">
      <Link
        to="/sessions/$sessionId"
        params={{ sessionId: thread.id }}
        title={`Open ${title}`}
        className="flex h-8 w-full min-w-0 items-center gap-2 rounded-md px-2 text-left transition-colors duration-150 hover:bg-surface-2"
      >
        <RunRowContent
          title={title}
          detail={detail}
          status={status}
          trailing={<ChevronRight size={13} className="shrink-0 text-ink-3" aria-hidden />}
        />
      </Link>
      {progress ? <PlanBar progress={progress} className="mb-1.5 px-2 pl-9" /> : null}
    </li>
  )
}

function threadStatus(state: string | undefined): ThreadStatus {
  const normalized = state?.toLowerCase()
  if (normalized === 'idle' || normalized === 'completed') return 'idle'
  if (normalized === 'failed' || normalized === 'errored' || normalized === 'error') return 'failed'
  if (normalized === 'cancelled' || normalized === 'canceled' || normalized === 'interrupted') return 'cancelled'
  return 'running'
}

function threadDetail(thread: SpawnedThreadView): string {
  const model = compactModel(thread.model)
  return [
    agentLabel(thread.agent),
    model ? withReasoningEffort(model, thread.reasoning_effort) : '',
    thread.archived ? 'Archived' : '',
  ]
    .filter(Boolean)
    .join(' · ')
}

function compactModel(model?: string): string {
  if (!model) return ''
  const parts = model.split('/').filter(Boolean)
  return parts.at(-1) ?? model
}

function withReasoningEffort(model: string, effort?: string): string {
  return effort ? `${model}/${effort}` : model
}

// One line: where the run stands, then what it is. Its agent, model or task
// shows on hover.
function RunRowContent({
  title,
  detail,
  status,
  trailing,
}: {
  title: string
  detail?: string
  status: RunStatus
  trailing?: ReactNode
}) {
  return (
    <>
      <span
        className={`inline-flex size-5 shrink-0 items-center justify-center ${status.className}`}
        title={status.label}
        aria-label={status.label}
      >
        <status.Icon size={14} className={status.spin ? 'animate-spin' : ''} aria-hidden />
      </span>
      <span className="min-w-0 flex-1 truncate text-[13px] text-ink" title={detail ? `${title}\n${detail}` : title}>
        {title}
      </span>
      {trailing}
    </>
  )
}

function SubagentsSection({ subagents }: { subagents: ProviderSubagentView[] }) {
  const groups = useMemo(() => groupSubagents(subagents), [subagents])
  const [runningOpen, setRunningOpen] = useState(true)
  const [finishedOpen, setFinishedOpen] = useState(true)
  const now = useNow(groups.running.length > 0)
  const wall = wallClockMs(subagents, now)
  return (
    <div className="flex flex-col gap-3">
      <p className="text-[13px] font-semibold text-primary">
        {subagents.length} {subagents.length === 1 ? 'subagent' : 'subagents'} in this chat
      </p>
      <div className="grid grid-cols-2 gap-2">
        <StatCard label="Steps" value={String(totalSteps(subagents))} />
        <StatCard label="Time" value={wall === null ? '–' : formatElapsed(wall)} />
      </div>
      <OverallProgress
        states={subagents.map(subagentStatus)}
        fractions={subagents.map((s) => {
          const p = entriesProgress(s.plan)
          return p ? p.done / p.total : undefined
        })}
      />
      {groups.running.length ? (
        <OverviewDisclosureSection
          title="Running"
          meta={groups.running.length}
          open={runningOpen}
          onToggle={() => setRunningOpen((value) => !value)}
        >
          <SubagentList items={groups.running} now={now} />
        </OverviewDisclosureSection>
      ) : null}
      {groups.finished.length ? (
        <OverviewDisclosureSection
          title="Finished"
          meta={groups.finished.length}
          open={finishedOpen}
          onToggle={() => setFinishedOpen((value) => !value)}
        >
          <SubagentList items={groups.finished} now={now} />
        </OverviewDisclosureSection>
      ) : null}
    </div>
  )
}

function useNow(active: boolean): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!active) return
    setNow(Date.now())
    const timer = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [active])
  return now
}

function StatCard({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-xl border border-border/60 bg-surface px-3 py-2">
      <p className="text-[11px] text-ink-3">{label}</p>
      <p className="text-[15px] font-semibold tabular-nums text-ink">{value}</p>
    </div>
  )
}

function SubagentList({ items, now }: { items: ProviderSubagentView[]; now: number }) {
  return (
    <ul className="mt-2 flex flex-col gap-2">
      {items.map((subagent) => (
        <SubagentCard key={subagent.key} subagent={subagent} now={now} />
      ))}
    </ul>
  )
}

function PixelAvatar({ id }: { id: string }) {
  const pixels = avatarPixels(id)
  const color = avatarColor(id)
  return (
    <svg viewBox="0 0 5 5" className="size-8 shrink-0 rounded-md bg-surface-2" shapeRendering="crispEdges" aria-hidden>
      {pixels.flatMap((row, y) =>
        row.map((on, x) => (on ? <rect key={`${x}-${y}`} x={x} y={y} width={1} height={1} fill={color} /> : null)),
      )}
    </svg>
  )
}

function SubagentCard({ subagent, now }: { subagent: ProviderSubagentView; now: number }) {
  const reduceMotion = useReducedMotion()
  const [stepsOpen, setStepsOpen] = useState(false)
  const state = subagentStatus(subagent)
  const running = state === 'running'
  const status = SUBAGENT_STATUS[state]
  const title = subagentTitle(subagent)
  const model = compactModel(subagent.model)
  const subline = [subagent.role?.trim() !== title ? subagent.role?.trim() : '', model ? formatModelLabel(model) : '', subagent.reasoning_effort]
    .filter(Boolean)
    .join(' · ')
  const recent = subagent.recent_steps ?? []
  const steps = subagent.steps ?? 0
  const hasSteps = steps > 0 || recent.length > 0
  const elapsedMs = subagentElapsedMs(subagent, now)
  const last = recent.at(-1)
  const previous = recent.slice(-4, -1).reverse()
  const omitted = stepsOmitted(subagent)
  const progress = entriesProgress(subagent.plan)
  const [planOpen, setPlanOpen] = useState(false)
  return (
    <li className={`min-w-0 rounded-xl border bg-surface px-3 py-2.5 ${running ? 'border-ok/40' : 'border-border/60'}`}>
      <div className="flex items-start gap-2.5">
        <PixelAvatar id={subagent.id} />
        <div className="min-w-0 flex-1">
          <p className="truncate text-[13px] font-medium text-ink" title={title}>
            {title}
          </p>
          {subline ? <p className="truncate text-[11px] text-ink-3">{subline}</p> : null}
        </div>
        <div className="flex shrink-0 items-center gap-1.5 text-[11px] tabular-nums text-ink-3">
          {running ? (
            <span
              className={`size-2 rounded-full bg-ok ${reduceMotion ? '' : 'animate-pulse'}`}
              aria-hidden
            />
          ) : (
            <status.Icon size={13} className={status.className} aria-hidden />
          )}
          <span className="sr-only">{status.label}</span>
          {elapsedMs !== null ? <span>{formatElapsed(elapsedMs)}</span> : null}
        </div>
      </div>
      <div className="mt-2 flex flex-col gap-0.5 text-[12px]">
        {hasSteps ? (
          <>
            {running ? (
              <p className="flex min-w-0 items-center gap-1.5 text-primary">
                <LoaderCircle size={12} className={`shrink-0 ${reduceMotion ? '' : 'animate-spin'}`} aria-hidden />
                <span className="min-w-0 truncate">
                  Step {steps || recent.length}
                  {last ? ` · ${last}` : ''}
                </span>
              </p>
            ) : (
              <p className={status.className}>
                {state === 'completed' ? `Done · ${steps || recent.length} steps` : state === 'failed' ? 'Failed' : 'Cancelled'}
              </p>
            )}
            {(running ? previous : recent.slice(-3).reverse()).map((step, index) => (
              <p key={`${index}-${step}`} className="truncate pl-[18px] text-ink-3">
                {step}
              </p>
            ))}
          </>
        ) : (
          <p className="line-clamp-2 text-ink-3">{subagentSummary(subagent.summary) ?? status.label}</p>
        )}
      </div>
      {progress && running ? (
        <PlanBar progress={progress} className="mt-2" />
      ) : (
        <StageTrack state={state} steps={steps || recent.length} />
      )}
      {subagent.plan?.length ? (
        <div className="mt-2">
          <button
            type="button"
            aria-expanded={planOpen}
            onClick={() => setPlanOpen((value) => !value)}
            className="flex cursor-pointer items-center gap-1 rounded-md text-[11px] text-ink-3 hover:text-ink-2"
          >
            <ChevronRight size={12} className={`transition-transform duration-150 ${planOpen ? 'rotate-90' : ''}`} aria-hidden />
            Plan · {progress?.done}/{progress?.total}
          </button>
          {planOpen ? (
            <ul className="mt-1 flex max-h-48 flex-col gap-0.5 overflow-y-auto text-[11px]">
              {subagent.plan.map((entry, index) => {
                const done = /^(completed|done)$/i.test(entry.status ?? '')
                const active = /in_progress/i.test(entry.status ?? '')
                return (
                  <li key={`${index}-${entry.content}`} className="flex min-w-0 items-center gap-1.5" title={entry.content}>
                    {done ? (
                      <CheckCircle2 size={11} className="shrink-0 text-ok" aria-hidden />
                    ) : active ? (
                      <LoaderCircle size={11} className={`shrink-0 text-primary ${reduceMotion ? '' : 'animate-spin'}`} aria-hidden />
                    ) : (
                      <span className="mx-[2px] size-[7px] shrink-0 rounded-full border border-ink-3/60" aria-hidden />
                    )}
                    <span className={`truncate ${done ? 'text-ink-3 line-through' : active ? 'text-ink' : 'text-ink-2'}`}>{entry.content}</span>
                  </li>
                )
              })}
            </ul>
          ) : null}
        </div>
      ) : null}
      {recent.length ? (
        <div className="mt-2">
          <button
            type="button"
            aria-expanded={stepsOpen}
            onClick={() => setStepsOpen((value) => !value)}
            className="flex cursor-pointer items-center gap-1 rounded-md text-[11px] text-ink-3 hover:text-ink-2"
          >
            <ChevronRight size={12} className={`transition-transform duration-150 ${stepsOpen ? 'rotate-90' : ''}`} aria-hidden />
            All {steps || recent.length} steps
          </button>
          {stepsOpen ? (
            <ol className="mt-1 flex max-h-48 flex-col gap-0.5 overflow-y-auto text-[11px] text-ink-3">
              {omitted ? <li className="text-ink-3">+{omitted} earlier</li> : null}
              {recent.map((step, index) => (
                <li key={`${index}-${step}`} className="truncate" title={step}>
                  {step}
                </li>
              ))}
            </ol>
          ) : null}
        </div>
      ) : null}
    </li>
  )
}

function subagentTitle(subagent: ProviderSubagentView): string {
  const name = subagent.name?.trim()
  const task = subagent.task?.trim()
  if (name && task && name.toLowerCase() === task.toLowerCase()) return humanizeSubagentTask(task)
  const displayName = name && /[_-]/.test(name) ? humanizeSubagentTask(name) : name
  return firstText(displayName, task ? humanizeSubagentTask(task) : undefined, subagent.role) || 'Subagent'
}

function humanizeSubagentTask(task: string): string {
  const text = task.replace(/[_-]+/g, ' ').replace(/\s+/g, ' ').trim()
  return text ? text[0].toUpperCase() + text.slice(1) : task
}

function subagentSummary(summary: string | undefined): string | undefined {
  const text = summary?.trim()
  if (!text || looksLikeOpaqueToolID(text)) return undefined
  switch (text.toLowerCase()) {
    case 'spawned':
    case 'working':
    case 'waiting':
    case 'wait finished':
    case 'responded':
      return undefined
    default:
      return text
  }
}

function firstText(...values: Array<string | undefined>): string {
  return values.find((value) => value?.trim())?.trim() ?? ''
}

// Where a run stands, as one bar: finished share solid, running share animated.
const SEGMENT_CLASS: Record<ProviderSubagentStatus, string> = {
  completed: 'bg-ok',
  running: 'bg-primary',
  failed: 'bg-danger',
  cancelled: 'bg-ink-3/50',
}

// `fractions` (per run, same order as `states`) lets a running run count the
// share of its plan that is done, so 50% means half the work, not half the runs.
export function OverallProgress({
  states,
  fractions = [],
  className = '',
}: {
  states: ProviderSubagentStatus[]
  fractions?: Array<number | undefined>
  className?: string
}) {
  const reduceMotion = useReducedMotion()
  const total = states.length
  if (total === 0) return null
  const count = (s: ProviderSubagentStatus) => states.filter((x) => x === s).length
  const done = count('completed')
  const running = count('running')
  const failed = count('failed')
  const ended = total - running
  const work = states.reduce((sum, s, i) => sum + (s === 'running' ? (fractions[i] ?? 0) : 1), 0)
  const pct = Math.round((work / total) * 100)
  const order: ProviderSubagentStatus[] = ['completed', 'failed', 'cancelled', 'running']
  const label = running
    ? `${ended} of ${total} finished · ${running} working`
    : failed
      ? `All finished · ${failed} failed`
      : 'All done'
  return (
    <div className={`flex flex-col gap-1.5 ${className}`}>
      <div className="flex items-baseline justify-between text-[11px] tabular-nums">
        <span className={running ? 'text-ink-2' : failed ? 'text-danger' : 'text-ok'}>{label}</span>
        <span className="font-mono text-ink-3">{pct}%</span>
      </div>
      <div
        className="flex h-1.5 gap-px overflow-hidden rounded-full bg-surface-2"
        role="progressbar"
        aria-valuemin={0}
        aria-valuemax={total}
        aria-valuenow={ended}
        aria-label={`${done} done, ${running} working, ${failed} failed of ${total}`}
      >
        {order.flatMap((s) =>
          states
            .filter((x) => x === s)
            .map((_, i) => (
              <span
                key={`${s}-${i}`}
                className={`h-full flex-1 ${SEGMENT_CLASS[s]} ${s === 'running' && !reduceMotion ? 'animate-pulse' : ''}`}
              />
            )),
        )}
      </div>
    </div>
  )
}

// A run with a plan: a bar filled to its done share, labelled with the step it
// is on.
export function PlanBar({ progress, className = '' }: { progress: PlanProgress; className?: string }) {
  const pct = Math.round((Math.min(progress.done / progress.total, 1)) * 100)
  return (
    <div className={`flex flex-col gap-1 ${className}`}>
      <div
        className="h-1 overflow-hidden rounded-full bg-surface-2"
        role="progressbar"
        aria-valuemin={0}
        aria-valuemax={progress.total}
        aria-valuenow={progress.done}
        aria-label={`${progress.done} of ${progress.total} steps done`}
      >
        <div className="h-full rounded-full bg-ok transition-[width] duration-500" style={{ width: `${pct}%` }} />
      </div>
      <p className="flex min-w-0 gap-1.5 text-[10px] tabular-nums text-ink-3">
        <span className="shrink-0 text-ink-2">
          {progress.done}/{progress.total}
        </span>
        {progress.current ? <span className="min-w-0 truncate" title={progress.current}>{progress.current}</span> : null}
      </p>
    </div>
  )
}

const STAGES = ['Started', 'Working', 'Done'] as const

// Per-run stage: a three-step track (Started, Working, Done) over a bar that
// sweeps while the run works and fills when it ends. Providers report no
// total step count, so a running bar is indeterminate rather than a guess.
function StageTrack({ state, steps }: { state: ProviderSubagentStatus; steps: number }) {
  const reduceMotion = useReducedMotion()
  const running = state === 'running'
  const reached = running ? (steps > 0 ? 1 : 0) : 2
  const endLabel = state === 'failed' ? 'Failed' : state === 'cancelled' ? 'Cancelled' : 'Done'
  const fill = state === 'failed' ? 'bg-danger' : state === 'cancelled' ? 'bg-ink-3/50' : 'bg-ok'
  return (
    <div className="mt-2 flex flex-col gap-1" aria-label={running ? `Working, step ${steps}` : endLabel}>
      <div className="relative h-1 overflow-hidden rounded-full bg-surface-2" aria-hidden>
        {running ? (
          reduceMotion ? (
            <div className="h-full w-2/5 rounded-full bg-primary" />
          ) : (
            <motion.div
              className="absolute inset-y-0 w-2/5 rounded-full bg-primary"
              initial={{ left: '-40%' }}
              animate={{ left: '100%' }}
              transition={{ duration: 1.4, ease: 'easeInOut', repeat: Infinity }}
            />
          )
        ) : (
          <div className={`h-full w-full rounded-full ${fill}`} />
        )}
      </div>
      <ol className="flex justify-between text-[10px] text-ink-3" aria-hidden>
        {STAGES.map((stage, i) => {
          const label = i === 2 ? endLabel : stage
          const active = i === reached
          const passed = i < reached
          return (
            <li key={stage} className="flex items-center gap-1">
              <span
                className={`size-1.5 rounded-full ${
                  passed || (active && !running)
                    ? i === 2
                      ? fill
                      : 'bg-ok'
                    : active
                      ? `bg-primary ${reduceMotion ? '' : 'animate-pulse'}`
                      : 'bg-surface-2'
                }`}
              />
              <span className={active ? 'text-ink-2' : ''}>{label}</span>
            </li>
          )
        })}
      </ol>
    </div>
  )
}
