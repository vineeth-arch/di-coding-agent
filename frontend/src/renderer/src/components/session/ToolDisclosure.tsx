import { ChevronRight } from 'lucide-react'
import { memo, useState } from 'react'
import { SystemEventRow } from './SystemEventRow'
import { ToolCallDetail } from './ToolCallContent'
import { compactionOf, hasToolCallDetail, toolRowSummary, type DisplayToolCall, type ToolRowStatus } from './toolPresentation'

const DOT: Record<ToolRowStatus, string> = {
  running: 'bg-running animate-pulse',
  failed: 'bg-destructive',
  done: 'bg-ink-3/60',
}

// One Claude Code style row: status dot, verb + target, duration, one-line
// result. Click expands the full tool detail; `verbose` expands every row.
export const ToolRow = memo(function ToolRow({ call, active, verbose }: { call: DisplayToolCall; active: boolean; verbose: boolean }) {
  const [open, setOpen] = useState(false)
  const row = toolRowSummary(call)
  const expandable = hasToolCallDetail(call)
  const expanded = expandable && (open || verbose)
  return (
    <div className="flex w-full flex-col">
      <button
        type="button"
        disabled={!expandable}
        aria-expanded={expandable ? expanded : undefined}
        onClick={() => setOpen((value) => !value)}
        className="group flex w-full min-w-0 items-center gap-2 rounded-md px-1 py-0.5 text-left text-[13px] transition-colors duration-150 enabled:cursor-pointer enabled:hover:bg-list-hover"
      >
        <span aria-hidden className={`size-1.5 shrink-0 rounded-full ${DOT[row.status]}`} />
        <span className="shrink-0 font-medium text-ink-2">{row.verb}</span>
        <span className="min-w-0 flex-1 truncate font-mono text-[12px] text-ink-3">{row.target}</span>
        {row.background ? <span className="shrink-0 text-[11px] text-running">{row.background}</span> : null}
        {row.duration ? <span className="shrink-0 text-[11px] tabular-nums text-ink-3">{row.duration}</span> : null}
        {expandable ? <ChevronRight aria-hidden className={`size-3 shrink-0 text-ink-3 transition-transform duration-150 ${expanded ? 'rotate-90' : ''}`} /> : null}
      </button>
      {row.result && !expanded ? <p className="truncate pl-[18px] text-[12px] text-ink-3">{row.result}</p> : null}
      {expanded ? <div className="pl-3"><ToolCallDetail call={call} active={active} /></div> : null}
    </div>
  )
})

export const ToolDisclosure = memo(function ToolDisclosure({
  calls,
  active = false,
  verbose = false,
}: {
  calls: DisplayToolCall[]
  active?: boolean
  /** Lane B's `verboseTranscript` view-state flag; expands every row. */
  verbose?: boolean
  /** Kept so existing callers compile; rows no longer animate in. */
  reveal?: boolean
}) {
  return (
    <div className="flex w-full max-w-[var(--prose-max)] flex-col gap-0.5">
      {calls.map((call, index) =>
        compactionOf(call) ? (
          <SystemEventRow key={call.id} compaction={call.compaction} />
        ) : (
          <ToolRow key={call.id} call={call} active={active && index === calls.length - 1} verbose={verbose} />
        ),
      )}
    </div>
  )
})
