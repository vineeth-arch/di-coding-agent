import { useCallback, useLayoutEffect, useRef, useState } from 'react'
import { notifyComposerDraft, subscribeComposerDraft } from '@/components/session/composerDraftChanges'
import { pruneTokens, type InlineToken } from './composerTokens'
import { hasSecret } from './secrets'

export type ComposerDraftStorage = 'session' | 'local'

export interface ComposerDraft {
  text: string
  tokens: Map<string, InlineToken>
}

type StoredComposerDraft = {
  text: string
  tokens: InlineToken[]
}

function emptyDraft(): ComposerDraft {
  return { text: '', tokens: new Map() }
}

function inlineTokenFrom(value: unknown): InlineToken | null {
  if (!value || typeof value !== 'object') return null
  const token = value as Record<string, unknown>
  const trigger = token.trigger
  const display = token.display
  const expansion = token.expansion
  if ((trigger !== '$' && trigger !== '@') || typeof display !== 'string' || !display || typeof expansion !== 'string') return null
  return { trigger, display, expansion }
}

function tokenMap(tokens: InlineToken[]): Map<string, InlineToken> {
  return new Map(tokens.map((token) => [token.display, token]))
}

function draftStore(kind: ComposerDraftStorage): Storage {
  return kind === 'local' ? localStorage : sessionStorage
}

// Drafts that must not or could not be written: they live until the app closes.
// Where storage works it keeps a marker without the text, so removing that
// entry drops the draft too.
const held = new Map<string, { draft: ComposerDraft; marked: boolean }>()
const MARKER = JSON.stringify({ text: '', tokens: [] })

const INDEX_KEY = 'jaz.composer.drafts'
const MAX_DRAFTS = 200
const MAX_DRAFT_CHARS = 500_000

/** Records a saved draft as the newest and drops the oldest past the limits. */
function bound(key: string, size: number): void {
  const index = (JSON.parse(localStorage.getItem(INDEX_KEY) ?? '[]') as [string, number][]).filter(([other]) => other !== key)
  if (size) index.push([key, size])
  let total = index.reduce((sum, [, chars]) => sum + chars, 0)
  while (index.length > 1 && (index.length > MAX_DRAFTS || total > MAX_DRAFT_CHARS)) {
    const [oldest, chars] = index.shift()!
    localStorage.removeItem(oldest)
    total -= chars
  }
  localStorage.setItem(INDEX_KEY, JSON.stringify(index))
}

export function readStoredDraft(key: string | undefined, kind: ComposerDraftStorage): ComposerDraft | null {
  if (!key) return null
  const kept = held.get(`${kind}:${key}`)
  try {
    const raw = draftStore(kind).getItem(key)
    if (kept && (raw !== null || !kept.marked)) return kept.draft
    if (!raw) return null
    const parsed = JSON.parse(raw) as unknown
    if (!parsed || typeof parsed !== 'object') return null
    const draft = parsed as Record<string, unknown>
    const text = typeof draft.text === 'string' ? draft.text : ''
    const tokens = Array.isArray(draft.tokens)
      ? draft.tokens.flatMap((token) => {
          const parsedToken = inlineTokenFrom(token)
          return parsedToken ? [parsedToken] : []
        })
      : []
    return { text, tokens: tokenMap(tokens) }
  } catch {
    return kept?.draft ?? null
  }
}

function storedDraftFrom(draft: ComposerDraft): StoredComposerDraft {
  return { text: draft.text, tokens: [...draft.tokens.values()] }
}

export function writeStoredDraft(
  key: string | undefined,
  kind: ComposerDraftStorage,
  draft: ComposerDraft,
): void {
  if (!key) return
  const id = `${kind}:${key}`
  const empty = !draft.text && draft.tokens.size === 0
  const secret = !empty && hasSecret(draft.text)
  held.delete(id)
  if (secret) held.set(id, { draft, marked: false })
  try {
    const raw = secret ? MARKER : JSON.stringify(storedDraftFrom(draft))
    if (empty) draftStore(kind).removeItem(key)
    else draftStore(kind).setItem(key, raw)
    if (secret) held.set(id, { draft, marked: true })
    if (kind === 'local') bound(key, empty ? 0 : raw.length)
  } catch {
    // Draft persistence must never block typing.
    if (!empty && !secret) held.set(id, { draft, marked: false })
  }
  notifyComposerDraft(kind, key, { field: 'text', value: draft })
}

/** Forgets a draft, for a sent message or a deleted thread. */
export function discardDraft(key: string, kind: ComposerDraftStorage): void {
  writeStoredDraft(key, kind, emptyDraft())
}

function normalizedDraft(draft: ComposerDraft): ComposerDraft {
  const tokens = pruneTokens(draft.tokens, draft.text)
  return tokens === draft.tokens ? draft : { ...draft, tokens }
}

function sameDraft(a: ComposerDraft, b: ComposerDraft): boolean {
  if (a.text !== b.text || a.tokens.size !== b.tokens.size) return false
  for (const [display, token] of a.tokens) {
    const other = b.tokens.get(display)
    if (!other || other.trigger !== token.trigger || other.expansion !== token.expansion) return false
  }
  return true
}

/** Adds text on its own line at the end of a composer's draft, open or not. */
export function appendToDraft(key: string, text: string, kind: ComposerDraftStorage = 'session'): void {
  const draft = readStoredDraft(key, kind) ?? emptyDraft()
  const start = draft.text.trimEnd()
  writeStoredDraft(key, kind, { ...draft, text: start ? `${start}\n\n${text}` : text })
}

export function useComposerDraft({
  storageKey,
  storage = 'session',
  initial,
  onTextChange,
}: {
  storageKey?: string
  storage?: ComposerDraftStorage
  /** fallback when nothing is stored (e.g. editing an existing loop); read once */
  initial?: () => ComposerDraft
  onTextChange?: (text: string) => void
}) {
  // Resolved once; the lazy initializer keeps a stable fallback identity.
  const [fallback] = useState(() => initial?.() ?? emptyDraft())
  const [draft, setDraftState] = useState(() => readStoredDraft(storageKey, storage) ?? fallback)
  const draftRef = useRef(draft)

  useLayoutEffect(() => {
    const restore = (next: ComposerDraft) => {
      draftRef.current = next
      setDraftState((current) => (sameDraft(current, next) ? current : next))
      onTextChange?.(next.text)
    }
    restore(readStoredDraft(storageKey, storage) ?? fallback)
    return subscribeComposerDraft(storage, storageKey, (change) => {
      if (change.field === 'text' && !sameDraft(draftRef.current, change.value)) {
        restore(change.value)
      }
    })
  }, [storage, storageKey, fallback, onTextChange])

  const setDraft = useCallback(
    (next: ComposerDraft) => {
      const draft = normalizedDraft(next)
      draftRef.current = draft
      setDraftState(draft)
      onTextChange?.(draft.text)
      writeStoredDraft(storageKey, storage, draft)
    },
    [onTextChange, storage, storageKey],
  )

  const clearDraft = useCallback(() => setDraft(emptyDraft()), [setDraft])

  const currentDraft = useCallback(() => draftRef.current, [])

  return {
    text: draft.text,
    tokens: draft.tokens,
    setDraft,
    clearDraft,
    currentDraft,
  }
}
