// Comments on diff lines, kept like composer drafts, per thread and repository.
// One holding a key lives only until the app closes.
import { useCallback, useSyncExternalStore } from 'react'
import type { DiffComment } from '@/lib/diff/comments'
import { hasSecret } from './secrets'
import { readStoredDraft, writeStoredDraft } from './useComposerDraft'

const cache = new Map<string, DiffComment[]>()
const listeners = new Set<() => void>()
const NONE: DiffComment[] = []

const storageKey = (scope: string) => `jaz.diffComments:${scope}`

export function readDiffComments(scope: string): DiffComment[] {
  let comments = cache.get(scope)
  if (!comments) {
    try {
      const stored = JSON.parse(readStoredDraft(storageKey(scope), 'local')?.text || '[]') as unknown
      comments = Array.isArray(stored) && stored.length ? (stored as DiffComment[]) : NONE
    } catch {
      comments = NONE
    }
    cache.set(scope, comments)
  }
  return comments
}

function write(scope: string, comments: DiffComment[]): void {
  cache.set(scope, comments)
  const safe = comments.filter((comment) => !hasSecret(comment.body) && !hasSecret(comment.lines.join('\n')))
  writeStoredDraft(storageKey(scope), 'local', { text: safe.length ? JSON.stringify(safe) : '', tokens: new Map() })
  for (const listener of listeners) listener()
}

export function saveDiffComment(scope: string, comment: DiffComment): void {
  const comments = readDiffComments(scope)
  const known = comments.some((other) => other.id === comment.id)
  write(scope, known ? comments.map((other) => (other.id === comment.id ? comment : other)) : [...comments, comment])
}

export function removeDiffComments(scope: string, ids: string[]): void {
  write(scope, readDiffComments(scope).filter((comment) => !ids.includes(comment.id)))
}

const subscribe = (listener: () => void) => {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

export function useDiffComments(scope: string) {
  const comments = useSyncExternalStore(subscribe, useCallback(() => readDiffComments(scope), [scope]), () => NONE)
  const save = useCallback((comment: DiffComment) => saveDiffComment(scope, comment), [scope])
  const remove = useCallback((id: string) => removeDiffComments(scope, [id]), [scope])
  return { comments, save, remove }
}
