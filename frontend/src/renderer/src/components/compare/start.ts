// Starting one ordinary thread per choice, through the same submission path as
// a single new chat, so every check on a new thread applies to each.
import { storedOpeningAttempt } from '@/components/session/openingAttempt'
import { hasSecret } from '@/components/session/secrets'
import { newThreadRequestID } from '@/lib/api/canonicalThreads'
import type { CreateSessionInput } from '@/lib/api/sessions'
import type { SendMessageOptions } from '@/lib/sendMessage'
import { submitNewSession } from '@/routes/-newSessionSubmission'
import { createComparison, setComparisonChoice, type CompareChoice } from './api'

export interface Submission {
  inputs: CreateSessionInput[]
  text: string
  options: SendMessageOptions
  /** How many files were attached; after a reload the files themselves are gone. */
  files: number
}

const PENDING = 'jaz.compare.pending:'
const LAST = 'jaz.compare.last:'
const held = new Map<string, Submission>()
const inFlight = new Set<string>()

export const isStarting = (id: string, index: number) => inFlight.has(`${id}:${index}`)

/** What Retry would send, or nothing when this window no longer has all of it. */
export function heldSubmission(id: string): Submission | undefined {
  const inMemory = held.get(id)
  if (inMemory) return inMemory
  try {
    const stored = JSON.parse(localStorage.getItem(PENDING + id) ?? 'null') as Submission | null
    return stored && !stored.files ? stored : undefined
  } catch {
    return undefined
  }
}

export async function startChoice(id: string, index: number): Promise<void> {
  const submission = heldSubmission(id)
  const key = `${id}:${index}`
  if (!submission || inFlight.has(key)) throw new Error('This message is no longer held. Start a new comparison.')
  inFlight.add(key)
  const attempt = storedOpeningAttempt(`compare:${key}`)
  try {
    let threadId = ''
    await submitNewSession(
      submission.inputs[index],
      submission.text,
      submission.options,
      (prompt) => { threadId = prompt.sessionId },
      {
        get current() { return attempt.current },
        // The request ID stays until the record holds the thread, so a retry
        // gets the same thread back and never a second one.
        set current(next) { if (next) attempt.current = next },
      },
    )
    await setComparisonChoice(id, index, { thread_id: threadId })
    attempt.current = undefined
  } catch (error) {
    await setComparisonChoice(id, index, { error: (error as Error).message }).catch(() => {})
    throw error
  } finally {
    inFlight.delete(key)
  }
}

/**
 * Saves the record, then starts every choice. A refusal throws before any
 * thread exists. `started` resolves as soon as one model has the message, or to
 * false when none does; `settled` once every model has been tried.
 */
export async function startComparison({ draftKey, directory, choices, submission }: {
  draftKey: string
  directory: string
  choices: CompareChoice[]
  submission: Submission
}): Promise<{ id: string; started: Promise<boolean>; settled: Promise<unknown> }> {
  // Sending the same thing again after nothing started reuses the comparison,
  // and with it the request IDs.
  const files = submission.options.files?.map(({ name, size, lastModified }) => [name, size, lastModified])
  const fingerprint = JSON.stringify([directory, submission.inputs, submission.text, { ...submission.options, files }])
  let id: string = newThreadRequestID()
  try {
    const last = JSON.parse(localStorage.getItem(LAST + draftKey) ?? 'null') as { id: string; fingerprint: string } | null
    if (last?.fingerprint === fingerprint) id = last.id
  } catch {
    // An unreadable record only loses the reuse.
  }
  await createComparison({ id, prompt: submission.text, directory, choices })
  held.set(id, submission)
  if (!hasSecret(submission.text)) {
    try {
      localStorage.setItem(PENDING + id, JSON.stringify({ ...submission, options: { ...submission.options, files: undefined } }))
      localStorage.setItem(LAST + draftKey, JSON.stringify({ id, fingerprint }))
    } catch {
      // Without storage, retry lasts until the app closes.
    }
  }
  const runs = choices.map((_, index) => startChoice(id, index))
  const started = Promise.any(runs).then(() => {
    localStorage.removeItem(LAST + draftKey)
    return true
  }, () => false)
  return { id, started, settled: Promise.allSettled(runs) }
}
