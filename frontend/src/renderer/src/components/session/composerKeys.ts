import { useSyncExternalStore } from 'react'

// Pure key/prefix logic for the composer, kept free of React so it is testable.

export const MODE_ORDER = ['default', 'acceptEdits', 'plan', 'bypassPermissions'] as const
export const ESC_ESC_WINDOW_MS = 600

/** Next mode for Shift+Tab: default -> acceptEdits -> plan -> default.
 *  bypassPermissions joins the cycle only when the agent offers it. */
export function nextMode(current: string, offered: readonly string[]): string | undefined {
  const cycle = MODE_ORDER.filter((mode) => offered.includes(mode))
  if (cycle.length < 2) return undefined
  const index = cycle.indexOf(current as (typeof MODE_ORDER)[number])
  return cycle[(index + 1) % cycle.length]
}

export type EscapeAction = 'cancel' | 'rewind' | 'arm' | 'none'

/** Esc while a turn runs cancels it. Esc twice within 600 ms on an empty,
 *  idle composer opens the rewind picker; the first press only arms it. */
export function escapeAction(input: { streaming: boolean; empty: boolean; lastEscAt: number | null; now: number }): EscapeAction {
  if (input.streaming) return 'cancel'
  if (!input.empty) return 'none'
  if (input.lastEscAt !== null && input.now - input.lastEscAt <= ESC_ESC_WINDOW_MS) return 'rewind'
  return 'arm'
}

export type PrefixCommand = { kind: 'bash'; command: string } | { kind: 'note'; note: string }

/** `!cmd` runs a shell command; `#note` is a memory note. Anything else is a normal prompt. */
export function parsePrefix(text: string): PrefixCommand | null {
  if (text.startsWith('!')) {
    const command = text.slice(1).trim()
    return command ? { kind: 'bash', command } : null
  }
  if (text.startsWith('#') && !text.startsWith('##') && !text.includes('\n')) {
    const note = text.slice(1).trim()
    return note ? { kind: 'note', note } : null
  }
  return null
}

/** The prompt a `!cmd` turn sends so the agent runs it with its Bash tool. */
export function bashRequestPrompt(command: string): string {
  return `Run this command with the Bash tool and show me its output:\n\n\`\`\`bash\n${command}\n\`\`\``
}

type KeyLike = { key: string; shiftKey?: boolean; ctrlKey?: boolean; metaKey?: boolean; altKey?: boolean }

export function isShiftTab(e: KeyLike): boolean {
  return e.key === 'Tab' && Boolean(e.shiftKey) && !e.ctrlKey && !e.metaKey && !e.altKey
}

export function isVerboseToggle(e: KeyLike): boolean {
  return e.key.toLowerCase() === 'o' && Boolean(e.ctrlKey) && !e.metaKey && !e.altKey && !e.shiftKey
}

// verboseTranscript: in-memory view state shared with the transcript (Lane C).
let verboseTranscript = false
const listeners = new Set<() => void>()
export const getVerboseTranscript = () => verboseTranscript
export function toggleVerboseTranscript(): boolean {
  verboseTranscript = !verboseTranscript
  listeners.forEach((l) => l())
  return verboseTranscript
}
export function useVerboseTranscript(): boolean {
  return useSyncExternalStore(
    (l) => (listeners.add(l), () => void listeners.delete(l)),
    getVerboseTranscript,
  )
}
