import type { SessionMessages } from '@/lib/api/types'
import { coalesceSessionEvents } from '@/lib/sessionEvents'
import { activePermissionIDs } from '@/lib/sessionPermissions'
import type { CompareChoice } from './api'

export function duplicatePairs(choices: CompareChoice[]): boolean {
  return new Set(choices.map((c) => JSON.stringify([c.agent, c.model ?? '', c.model_provider ?? '']))).size < choices.length
}

export type ColumnState = 'starting' | 'not_started' | 'needs_you' | 'running' | 'failed' | 'done' | 'no_reply' | 'deleted'

export const STATE_LABELS: Record<ColumnState, string> = {
  starting: 'Starting',
  not_started: 'Not started',
  needs_you: 'Needs you',
  running: 'Running',
  failed: 'Failed',
  done: 'Done',
  no_reply: 'No reply yet',
  deleted: 'Deleted',
}

/** The last thing the model said in its own thread. */
export function finalReply(threadId: string, data: SessionMessages): { text: string; at: string } | undefined {
  const event = coalesceSessionEvents(data.events).findLast((item) =>
    (item.type === 'acp_message' || item.type === 'acp') && item.session_id === threadId &&
    item.acp?.assistant_phase !== 'commentary' && item.content?.trim())
  const message = data.messages.findLast((item) => item.role === 'assistant' && item.content.trim())
  const fromEvent = event?.content ? { text: event.content, at: event.at } : undefined
  const fromMessage = message ? { text: message.content, at: message.created_at } : undefined
  if (!fromEvent || !fromMessage) return fromEvent ?? fromMessage
  return Date.parse(fromMessage.at) > Date.parse(fromEvent.at) ? fromMessage : fromEvent
}

export function columnState(choice: CompareChoice, data: SessionMessages | undefined, starting: boolean): ColumnState {
  if (choice.deleted) return 'deleted'
  if (!choice.thread_id) return starting ? 'starting' : choice.error ? 'failed' : 'not_started'
  if (!data) return 'starting'
  const { session, acp_state: state } = data
  if (session.status === 'running' || state === 'running' || state === 'starting' || session.queued_messages?.length) {
    const waiting = activePermissionIDs(data.events, [...data.acp_permissions ?? [], ...data.acp_child_permissions ?? []])
    return waiting.size ? 'needs_you' : 'running'
  }
  if (session.status === 'error' || session.status === 'interrupted' || data.acp_error) return 'failed'
  return finalReply(choice.thread_id, data) ? 'done' : 'no_reply'
}

export interface Column {
  choice: CompareChoice
  name: string
  state: ColumnState
  changedFiles?: number
}

/** What keeping one column does: which chats are archived, and how to say it. */
export function keepPlan(columns: Column[], kept: number) {
  const others = columns.filter((column, index) => index !== kept && column.choice.thread_id && !column.choice.deleted)
  return {
    archive: others.map((column) => column.choice.thread_id!),
    lines: others.map((column) => {
      const files = column.changedFiles === undefined ? 'changes unknown'
        : `${column.changedFiles} changed ${column.changedFiles === 1 ? 'file' : 'files'}`
      return `${column.name}: ${STATE_LABELS[column.state].toLowerCase()}, ${files}`
    }),
  }
}
