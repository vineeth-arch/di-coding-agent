// The first message of a new chat keeps its request ID across a reload until the
// server accepts it, so sending it again cannot make a second thread.
import type { OpeningAttempt } from '@/routes/-newSessionSubmission'
import { fromWire } from './draftWire'
import { hasSecret } from './secrets'
import { readStoredDraft, writeStoredDraft } from './useComposerDraft'

const PREFIX = 'jaz.composer.opening:'

function load(key: string): OpeningAttempt | undefined {
  try {
    return (JSON.parse(localStorage.getItem(PREFIX + key) ?? 'null') as OpeningAttempt | null) ?? undefined
  } catch {
    return undefined
  }
}

// A draft holding a key is not saved, so the delivery copy puts it back.
function restoreHeldText(draftKey: string, attempt: OpeningAttempt): void {
  if (readStoredDraft(draftKey, 'local')?.text) return
  try {
    const [, message] = JSON.parse(attempt.fingerprint) as [unknown, { text?: string }]
    if (message.text && hasSecret(message.text)) writeStoredDraft(draftKey, 'local', fromWire(message.text))
  } catch {
    // An unreadable record only loses the restore.
  }
}

/** The `attempt` argument of submitNewSession, saved under the draft's key. */
export function storedOpeningAttempt(draftKey: string): { current: OpeningAttempt | undefined } {
  let current = load(draftKey)
  if (current) restoreHeldText(draftKey, current)
  return {
    get current() {
      return current
    },
    set current(next) {
      current = next
      try {
        if (next) localStorage.setItem(PREFIX + draftKey, JSON.stringify(next))
        else localStorage.removeItem(PREFIX + draftKey)
      } catch {
        // Without storage the attempt lives until the app closes.
      }
    },
  }
}
