import { useSyncExternalStore } from 'react'
import type { OutboxEntry } from '@/lib/api/sessions'
import type { Attachment, ChatMessage } from '@/lib/api/types'
import type { SendMessageOptions } from '@/lib/sendMessage'

export type TranscriptMessage = ChatMessage & { outbox?: { id: string; savedAt?: string } }

export type OutboxChatMessage = Omit<ChatMessage, 'seq' | 'role' | 'delivery'> & { role: 'user' }

export interface PendingUserMessage {
  id: string
  baselineMessageSeq: number
  message: OutboxChatMessage
}

export interface OutboxMessage extends PendingUserMessage {
  state: 'sending' | 'sent' | 'delivered' | 'failed'
  error?: string
}

// What a send needs to go out again.
export interface OutboxSend extends OutboxMessage {
  text: string
  options: SendMessageOptions
  uploaded: Attachment[]
}

export function pendingChatMessage({ id, message }: PendingUserMessage, seq = 0): ChatMessage {
  return { ...message, seq, from_user: true, client_message_id: id }
}

export function sameSender(a?: string, b?: string): boolean {
  return !a || !b || a === b
}

export function isRecordedSend(message: ChatMessage, id: string, actor?: string): boolean {
  return message.role === 'user' && message.from_user === true &&
    message.client_message_id === id && sameSender(message.actor_user_id, actor)
}

export function outboxTranscript(
  messages: ChatMessage[],
  outbox: OutboxMessage[],
  actor?: string,
  durable: OutboxEntry[] = [],
): { messages: TranscriptMessage[]; settled: string[] } {
  const out: TranscriptMessage[] = messages.slice()
  const claimed = new Set<number>()
  const settled: string[] = []
  let seq = (messages.at(-1)?.seq ?? 0) + 1_000_000
  for (const entry of outbox) {
    let index = messages.findIndex((message, at) => !claimed.has(at) && isRecordedSend(message, entry.id, actor))
    // Older servers may omit the ID. Settling a failed send requires its receipt.
    if (index === -1 && entry.state !== 'failed') {
      const text = entry.message.content.trim()
      index = messages.findIndex((message, at) =>
        !claimed.has(at) &&
        !message.client_message_id &&
        message.seq > entry.baselineMessageSeq &&
        message.role === 'user' &&
        message.from_user === true &&
        sameSender(message.actor_user_id, actor) &&
        message.content.trim() === text &&
        matchingQuotes(entry.message.blocks, message.blocks),
      )
    }
    if (index !== -1) {
      claimed.add(index)
      // The send time stays the turn's start while its turn streams: the saved
      // row is stamped later than the turn's first events.
      if (entry.state === 'delivered' || entry.state === 'failed') settled.push(entry.id)
      else out[index] = {
        ...messages[index], created_at: entry.message.created_at,
        outbox: { id: entry.id, savedAt: messages[index].created_at },
      }
      continue
    }
    const message = { ...pendingChatMessage(entry, seq++), outbox: { id: entry.id } }
    if (actor) message.actor_user_id = actor
    out.push(entry.state === 'sending' || entry.state === 'failed'
      ? { ...message, delivery: { id: entry.id, state: entry.state, error: entry.error } }
      : message)
  }
  for (const entry of durable) {
    const id = entry.client_request_id
    const index = out.findIndex((row) => isRecordedSend(row, id, actor))
    const delivery: ChatMessage['delivery'] = { id, state: entry.error ? 'failed' : 'pending', error: entry.error }
    if (index !== -1) {
      out[index] = { ...out[index], delivery }
    } else {
      out.push({
        seq: seq++, role: 'user', from_user: true, actor_user_id: actor, client_message_id: id,
        created_at: entry.created_at, content: entry.text, blocks: [], delivery,
      })
    }
  }
  return { messages: out, settled }
}

function matchingQuotes(draft: ChatMessage['blocks'], saved: ChatMessage['blocks']): boolean {
  const quotes = draft?.filter((block) => block.type === 'quote') ?? []
  const other = saved?.filter((block) => block.type === 'quote') ?? []
  return quotes.length === other.length && quotes.every((quote, i) =>
    quote.text === other[i].text && (quote.comment ?? '') === (other[i].comment ?? ''),
  )
}

// Outboxes outlive the thread view and a reload: a message that may not have
// arrived keeps its ID, so sending it again cannot make a second copy.
const boxes = new Map<string, OutboxSend[]>()
const listeners = new Set<() => void>()
const STORAGE_PREFIX = 'dicoding.outbox:'
const UNCONFIRMED = 'The app closed before this was confirmed as sent.'
const FILES_LOST = 'Its files were not uploaded. Retry sends the text only.'
let scope = ''

// The server and account the outbox belongs to. Nothing is stored without one.
export function setOutboxScope(next: string) {
  if (next === scope) return
  scope = next
  boxes.clear()
  notify()
}

function notify() {
  for (const listener of listeners) listener()
}

const storageKey = (sessionId: string) => STORAGE_PREFIX + JSON.stringify([scope, sessionId])

function restore(sessionId: string): OutboxSend[] {
  if (!scope) return []
  try {
    const saved = JSON.parse(localStorage.getItem(storageKey(sessionId)) ?? '[]') as OutboxSend[]
    return saved.map((entry) => entry.state === 'sending' ? { ...entry, state: 'failed', error: UNCONFIRMED } : entry)
  } catch {
    return []
  }
}

// Accepted messages are the server's to keep.
function persist(sessionId: string, entries: OutboxSend[]) {
  if (!scope) return
  const unsent = entries
    .filter((entry) => entry.state === 'sending' || entry.state === 'failed')
    .map((entry) => entry.options.files?.length
      ? { ...entry, state: 'failed', error: FILES_LOST, options: { ...entry.options, files: undefined } }
      : entry)
  try {
    if (unsent.length) localStorage.setItem(storageKey(sessionId), JSON.stringify(unsent))
    else localStorage.removeItem(storageKey(sessionId))
  } catch {
    // Full or blocked storage: the message still lives until the app closes.
  }
}

function write(sessionId: string, next: OutboxSend[]) {
  boxes.set(sessionId, next)
  persist(sessionId, next)
  notify()
}

export function outbox(sessionId: string): OutboxSend[] {
  let box = boxes.get(sessionId)
  if (!box) boxes.set(sessionId, box = restore(sessionId))
  return box
}

export function putOutboxMessage(sessionId: string, entry: OutboxSend) {
  const current = outbox(sessionId)
  write(sessionId, current.some((item) => item.id === entry.id)
    ? current.map((item) => (item.id === entry.id ? entry : item))
    : [...current, entry])
}

export function patchOutboxMessage(sessionId: string, id: string, patch: Partial<OutboxSend>) {
  const current = outbox(sessionId)
  if (current.some((item) => item.id === id)) {
    write(sessionId, current.map((item) => (item.id === id ? { ...item, ...patch } : item)))
  }
}

export function removeOutboxMessages(sessionId: string, ids: string[]) {
  const current = outbox(sessionId)
  const next = current.filter((item) => !ids.includes(item.id))
  if (next.length !== current.length) write(sessionId, next)
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

export function useOutbox(sessionId: string): OutboxSend[] {
  return useSyncExternalStore(subscribe, () => outbox(sessionId), () => outbox(sessionId))
}
