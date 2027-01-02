import { ChevronRight } from 'lucide-react'
import { memo, useMemo, useState } from 'react'
import { useInlineDiffs, useInlineShellCommands } from '@/lib/appearance'
import { EditDiffBlock, hasInlineDiff } from './EditDiffBlock'
import { ShellCommandBlock, hasInlineShellCommand } from './ShellCommandBlock'
import { SystemEventRow } from './SystemEventRow'
import { HumanToolPreview } from './ToolCallContent'
import { isAlwaysShownCall } from './toolVisibility'
import { ToolActivityReveal } from './ToolActivityReveal'
import { ToolRawDetails } from './ToolRawDetails'
import { useHiddenSteps } from './HiddenSteps'
import {
  compactionOf,
  hasExpandableToolDetail,
  toolCallPresentation,
  toolRowSummary,
  type DisplayToolCall,
  type ToolRowStatus,
} from './toolPresentation'

const DOT: Record<ToolRowStatus, string> = {
  running: 'bg-running animate-pulse',
  failed: 'bg-destructive',
  done: 'bg-ink-3/60',
}
const STATUS_WORD: Record<ToolRowStatus, string> = { running: 'Running: ', failed: 'Failed: ', done: '' }

// One Claude Code style row: status dot, verb + target, duration, one-line
// result. Click expands the tool's input/output; `verbose` and find-in-page
// expand every row.
export const ToolRow = memo(function ToolRow({
  call,
  verbose,
  findActive,
  reveal,
}: {
  call: DisplayToolCall
  verbose: boolean
  findActive: boolean
  reveal: boolean
}) {
  const [open, setOpen] = useState(false)
  const row = useMemo(() => toolRowSummary(call), [call])
  const expandable = useMemo(() => hasExpandableToolDetail(call), [call])
  const expanded = expandable && (open || verbose || findActive)
  const presentation = useMemo(() => (expanded ? toolCallPresentation(call) : undefined), [call, expanded])
  return (
    <div className="flex w-full flex-col">
      <button
        type="button"
        disabled={!expandable}
        aria-expanded={expandable ? expanded : undefined}
        onClick={() => setOpen((value) => !value)}
        className="group flex w-full min-w-0 items-center rounded-md px-1 py-0.5 text-left text-[13px] transition-colors duration-150 enabled:cursor-pointer enabled:hover:bg-list-hover"
      >
        <ToolActivityReveal reveal={reveal} className="flex min-w-0 flex-1 items-center gap-2">
          <span aria-hidden className={`size-1.5 shrink-0 rounded-full ${DOT[row.status]}`} />
          <span className="sr-only">{STATUS_WORD[row.status]}</span>
          <span className="shrink-0 font-medium text-ink-2">{row.verb}</span>
          <span className="min-w-0 flex-1 truncate font-mono text-[12px] text-ink-3">{row.target}</span>
          {row.background ? <span className="shrink-0 text-[11px] text-running">{row.background}</span> : null}
          {row.duration ? <span className="shrink-0 text-[11px] tabular-nums text-ink-3">{row.duration}</span> : null}
          {expandable ? (
            <ChevronRight aria-hidden className={`size-3 shrink-0 text-ink-3 transition-transform duration-150 motion-reduce:transition-none ${expanded ? 'rotate-90' : ''}`} />
          ) : null}
        </ToolActivityReveal>
      </button>
      {row.result && !expanded ? <p className="truncate pl-[18px] text-[12px] text-ink-3">{row.result}</p> : null}
      {expanded && presentation ? (
        <div className="pl-3">
          <HumanToolPreview call={call} category={presentation.category} preview={presentation.preview} />
          <ToolRawDetails input={call.raw_input} output={presentation.output} />
        </div>
      ) : null}
    </div>
  )
})

export const ToolDisclosure = memo(function ToolDisclosure({
  calls,
  active = false,
  reveal = false,
  verbose = false,
  findActive = false,
}: {
  calls: DisplayToolCall[]
  active?: boolean
  reveal?: boolean
  /** Lane B's `verboseTranscript` view-state flag; expands every row. */
  verbose?: boolean
  findActive?: boolean
}) {
  const inlineDiffs = useInlineDiffs()
  const inlineShell = useInlineShellCommands()
  const { shown, line } = useHiddenSteps(calls, (call) => Boolean(compactionOf(call)) || isAlwaysShownCall(call), findActive)
  return (
    <div className="flex w-full max-w-[var(--prose-max)] flex-col gap-0.5">
      {line}
      {shown.map((call, index) => {
        const key = `${call.id}-${index}`
        if (compactionOf(call)) return <SystemEventRow key={key} compaction={call.compaction} />
        if (inlineDiffs && hasInlineDiff(call)) return <EditDiffBlock key={key} call={call} />
        if (inlineShell && hasInlineShellCommand(call)) {
          return <ShellCommandBlock key={key} call={call} active={active && call === calls.at(-1)} reveal={reveal} />
        }
        return <ToolRow key={key} call={call} verbose={verbose} findActive={findActive} reveal={reveal} />
      })}
    </div>
  )
})
