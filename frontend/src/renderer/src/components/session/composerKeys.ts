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

/** Rewinding code rewrites files on disk, so it needs a confirm step. */
export const rewritesFiles = (restore: 'both' | 'code' | 'conversation'): boolean => restore !== 'conversation'

export type EscapeAction = 'cancel' | 'rewind' | 'arm' | 'none'

/** Esc while a turn runs cancels it. Esc twice within 600 ms on an empty,
 *  idle composer opens the rewind picker; the first press only arms it. */
export function escapeAction(input: { streaming: boolean; empty: boolean; lastEscAt: number | null; now: number; repeat?: boolean }): EscapeAction {
  if (input.repeat) return 'none'
  if (input.streaming) return 'cancel'
  if (!input.empty) return 'none'
  if (input.lastEscAt !== null && input.now - input.lastEscAt <= ESC_ESC_WINDOW_MS) return 'rewind'
  return 'arm'
}

/** Only a plain 'arm' press starts the double-Esc window; a cancel never does. */
export const escArmedAt = (action: EscapeAction, now: number): number | null => (action === 'arm' ? now : null)

export type PrefixCommand = { kind: 'bash'; command: string } | { kind: 'note'; note: string }

/** `!cmd` runs a single-line shell command; `#note` is a single-line memory note.
 *  `# Title`, `#42 fix`, `##`, `!= x`, `!!`, `! x` and multi-line text are normal prompts. */
export function parsePrefix(text: string): PrefixCommand | null {
  if (text.includes('\n')) return null
  if (text.startsWith('!') && /^!(?![\s!=])./.test(text)) return { kind: 'bash', command: text.slice(1).trim() }
  if (text.startsWith('#') && /^#(?![\s\d#])./.test(text)) return { kind: 'note', note: text.slice(1).trim() }
  return null
}

const CONFIG_PANEL_COMMANDS = ['hooks', 'permissions', 'agents', 'memory', 'context', 'cost', 'mcp'] as const

/** `/hooks`, `/permissions`, ... typed alone open a config panel instead of sending.
 *  Returns the panel name, or null for anything else (extra text, other commands). */
export function configPanelCommand(text: string): string | null {
  const match = /^\/([a-z]+)$/.exec(text.trim())
  return match && (CONFIG_PANEL_COMMANDS as readonly string[]).includes(match[1]!) ? match[1]! : null
}

/** The prompt a `!cmd` turn sends so the agent runs it with its Bash tool.
 *  The fence is longer than any backtick run inside the command. */
export function bashRequestPrompt(command: string): string {
  const longest = Math.max(0, ...(command.match(/`+/g) ?? []).map((run) => run.length))
  const fence = '`'.repeat(Math.max(3, longest + 1))
  return `Run this command with the Bash tool and show me its output:\n\n${fence}bash\n${command}\n${fence}`
}

type ReadResult = { ok: boolean; status: number; text: () => Promise<string> }

/** Appends `- note` to a notes file. Only a 404 read means "no file yet";
 *  any other failed read throws so the existing content is never overwritten. */
export async function appendNote(read: () => Promise<ReadResult>, write: (body: string) => Promise<unknown>, note: string): Promise<void> {
  const res = await read()
  let existing = ''
  if (res.status !== 404) {
    if (!res.ok) throw new Error(`Reading the notes file failed (${res.status})`)
    existing = await res.text()
  }
  await write(`${existing}${existing && !existing.endsWith('\n') ? '\n' : ''}- ${note}\n`)
}

type KeyLike = { key: string; isComposing?: boolean; shiftKey?: boolean; ctrlKey?: boolean; metaKey?: boolean; altKey?: boolean }

export function isShiftTab(e: KeyLike): boolean {
  return !e.isComposing && e.key === 'Tab' && Boolean(e.shiftKey) && !e.ctrlKey && !e.metaKey && !e.altKey
}

export function isVerboseToggle(e: KeyLike): boolean {
  return !e.isComposing && e.key.toLowerCase() === 'o' && Boolean(e.ctrlKey) && !e.metaKey && !e.altKey && !e.shiftKey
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
    () => false,
  )
}
