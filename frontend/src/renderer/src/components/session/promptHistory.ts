// Up and Down through the prompts already sent in a thread.
import { hasSecret } from './secrets'

export interface HistoryPosition {
  index: number
  /** the recalled text as shown; once edited it is an ordinary draft */
  text: string
}

export function historyPrompts(messages: Array<{ text: string }>): string[] {
  return messages
    .map((message) => message.text)
    .filter((text, index, all) => text.trim() && text !== all[index - 1] && !hasSecret(text))
}

/** What an arrow key does: null leaves it to the textarea, `at: null` empties the box. */
export function historyStep({
  key,
  text,
  caret,
  singleLine,
  prompts,
  at,
  show = (prompt) => prompt,
}: {
  key: string
  text: string
  caret: number
  singleLine: boolean
  prompts: string[]
  at: HistoryPosition | null
  /** a stored prompt as the box displays it */
  show?: (prompt: string) => string
}): { at: HistoryPosition | null } | null {
  if (key !== 'ArrowUp' && key !== 'ArrowDown') return null
  const up = key === 'ArrowUp'
  const recalled = at && at.text === text ? at.index : null
  if (recalled === null) {
    if (text !== '' || !up) return null
  } else {
    // Only from the edge the arrow points at, so it still moves the caret.
    const near = up ? 0 : text.length
    if (caret !== near && !(singleLine && (caret === 0 || caret === text.length))) return null
  }
  const index = (recalled ?? prompts.length) + (up ? -1 : 1)
  if (index < 0) return null
  if (index >= prompts.length) return { at: null }
  return { at: { index, text: show(prompts[index]!) } }
}
