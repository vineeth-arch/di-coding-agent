// One stashed draft per thread: the shortcut puts the text aside and, in an
// empty box, brings it back.
import { hasSecret } from './secrets'
import { discardDraft, readStoredDraft, writeStoredDraft, type ComposerDraft } from './useComposerDraft'

const stashKey = (draftKey: string) => `jaz.composer.stash:${draftKey}`

export function readStash(draftKey: string): ComposerDraft | null {
  const draft = readStoredDraft(stashKey(draftKey), 'local')
  return draft?.text ? draft : null
}

/** What the shortcut does: the next draft for the box, why not, or nothing. */
export function toggleStash(draftKey: string, current: ComposerDraft): { next: ComposerDraft; refused?: never } | { refused: string; next?: never } | null {
  const stashed = readStash(draftKey)
  if (!current.text.trim()) {
    if (!stashed) return null
    discardDraft(stashKey(draftKey), 'local')
    return { next: stashed }
  }
  if (stashed) return { refused: 'Something is already stashed. Empty the box to bring it back.' }
  if (hasSecret(current.text)) return { refused: 'Not stashed: this looks like it contains a key.' }
  writeStoredDraft(stashKey(draftKey), 'local', current)
  return { next: { text: '', tokens: new Map() } }
}

export function isStashKey(e: { key: string; metaKey?: boolean; ctrlKey?: boolean; shiftKey?: boolean; altKey?: boolean; isComposing?: boolean }): boolean {
  return !e.isComposing && e.key.toLowerCase() === 'x' && Boolean(e.metaKey || e.ctrlKey) && Boolean(e.shiftKey) && !e.altKey
}

export function discardThreadDrafts(threadId: string): void {
  const draftKey = `jaz.sessionDraft.${threadId}`
  discardDraft(draftKey, 'local')
  discardDraft(stashKey(draftKey), 'local')
  discardDraft(`jaz.diffComments:${threadId}:`, 'local')
}
