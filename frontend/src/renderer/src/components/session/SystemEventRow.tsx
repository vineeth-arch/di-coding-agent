import { ArrowDownLeft, ArrowLeftRight, ArrowUpRight, BookOpen, CalendarPlus, CircleAlert, Clock3, type LucideIcon, PenLine, TriangleAlert, Users } from 'lucide-react'
import { agentLabel } from '@/lib/agentLabel'
import type { ACPCompaction } from '@/lib/api/canonicalThreadTypes'
import type { BotActivityEvent, SessionEvent } from '@/lib/api/types'
import { compactionLabel } from './toolPresentation'

const ACTIVITY: Record<BotActivityEvent['kind'], [LucideIcon, (label: string) => string]> = {
  routine: [Clock3, (label) => label],
  message_sent: [ArrowUpRight, (label) => `Messaged ${label}`],
  message_received: [ArrowDownLeft, (label) => `Message from ${label}`],
  group: [Users, (label) => `In ${label}`],
  unreachable: [CircleAlert, (label) => `Couldn't reach ${label}`],
  file_changed: [BookOpen, (label) => `Updated ${label}`],
  file_edited: [PenLine, (label) => `You edited ${label}`],
}

// What woke a bot, or what it set up, as one quiet centered line; with `onOpen`
// the line opens what it names.
export function SystemEventRow({ event, compaction, onOpen }: { event?: SessionEvent; compaction?: ACPCompaction; onOpen?: () => void }) {
  const boundary = compaction ?? event?.acp?.tool_calls?.find((call) => call.compaction)?.compaction
  if (boundary) {
    return (
      <div role="separator" aria-label={compactionLabel(boundary)} className="flex w-full items-center gap-3 py-2 text-[12px] text-ink-3">
        <span aria-hidden className="h-px flex-1 bg-border/70" />
        <span className="shrink-0 tabular-nums">{compactionLabel(boundary)}</span>
        <span aria-hidden className="h-px flex-1 bg-border/70" />
      </div>
    )
  }
  if (!event) return null
  if (event.type === 'agent_notice' || (event.type === 'agent_switch' && event.acp?.origin === 'model_switch_reverted')) {
    return (
      <div role="alert" className="mx-auto flex max-w-full items-start gap-2 rounded-control border border-running/40 bg-running/10 px-3 py-2 text-[13px] text-ink">
        <TriangleAlert size={14} aria-hidden className="mt-0.5 shrink-0 text-running" />
        <span className="min-w-0 break-words">{event.content}</span>
      </div>
    )
  }
  const [Icon, text] = event.bot_activity
    ? ACTIVITY[event.bot_activity.kind]
    : event.type === 'agent_switch'
      ? [ArrowLeftRight, (label: string) => `Switched to ${agentLabel(label)}`]
      : [CalendarPlus, (label: string) => `Created routine · ${label}`]
  const line = (
    <>
      <Icon size={12} aria-hidden className="shrink-0" />
      <span className="truncate">{text(event.bot_activity?.label ?? event.loop_created?.loop_name ?? event.content ?? '')}</span>
    </>
  )
  return onOpen ? (
    <button
      type="button"
      onClick={onOpen}
      className="mx-auto flex min-w-0 max-w-full cursor-pointer items-center justify-center gap-1.5 rounded-md px-2 py-1 text-[12px] text-ink-3 transition-colors duration-150 hover:bg-list-hover hover:text-ink-2"
    >
      {line}
    </button>
  ) : (
    <p className="flex min-w-0 items-center justify-center gap-1.5 py-1 text-[12px] text-ink-3">{line}</p>
  )
}
