import { useEffect, useRef, type KeyboardEvent, type ReactNode, type RefObject } from 'react'
import { EyeOff } from 'lucide-react'
import { KeyboardShortcut } from '@/components/ui/KeyboardShortcut'
import { SwitchRow } from '@/components/ui/Switch'
import { useToast } from '@/components/ui/toast'
import { isVerboseToggle, isZenToggle, toggleVerboseTranscript, toggleZenTranscript, useZenTranscript } from './composerKeys'
import { fromWire } from './draftWire'
import type { MentionInput } from './MentionInput'
import { historyPrompts, historyStep, type HistoryPosition } from './promptHistory'
import { isStashKey, readStash, toggleStash } from './stash'

function isSingleLine(el: HTMLTextAreaElement, text: string): boolean {
  if (text.includes('\n')) return false
  const style = getComputedStyle(el)
  return el.scrollHeight - parseFloat(style.paddingTop) - parseFloat(style.paddingBottom) < 2 * parseFloat(style.lineHeight)
}

// Prompt history, the stash and the transcript view keys, kept out of the composer body.
export function useComposerExtras({
  mention,
  storageKey,
  messages,
  rootRef,
  verboseKey,
}: {
  mention: MentionInput
  storageKey?: string
  /** the thread's sent prompts, oldest first */
  messages?: Array<{ text: string }>
  rootRef: RefObject<HTMLElement | null>
  /** Ctrl+O toggles the verbose transcript */
  verboseKey?: boolean
}): { onKeyDown: (e: KeyboardEvent<HTMLTextAreaElement>) => boolean; stashHint: ReactNode; zenRow: ReactNode } {
  const zen = useZenTranscript()
  const toast = useToast()
  const at = useRef<HistoryPosition | null>(null)

  // Chords act only when the key comes from inside this composer.
  useEffect(() => {
    const onKeyDown = (event: globalThis.KeyboardEvent) => {
      const isZen = isZenToggle(event)
      if (event.defaultPrevented || !(isZen || (verboseKey && isVerboseToggle(event)))) return
      if (!(event.target instanceof Node) || !rootRef.current?.contains(event.target)) return
      event.preventDefault()
      toast(isZen
        ? `Zen view ${toggleZenTranscript() ? 'on' : 'off'}`
        : `Verbose transcript ${toggleVerboseTranscript() ? 'on' : 'off'}`)
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [rootRef, toast, verboseKey])

  const stash = () => {
    if (!storageKey) return
    const result = toggleStash(storageKey, mention.currentDraft())
    if (result?.refused !== undefined) toast(result.refused)
    else if (result) mention.restore(result.next, { quiet: true })
  }

  const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (isStashKey({ ...e, isComposing: e.nativeEvent.isComposing })) {
      e.preventDefault()
      stash()
      return true
    }
    if (!messages || e.shiftKey || e.metaKey || e.ctrlKey || e.altKey) return false
    if (e.key !== 'ArrowUp' && e.key !== 'ArrowDown') return false
    const el = e.currentTarget
    if (el.selectionStart !== el.selectionEnd) return false
    const prompts = historyPrompts(messages)
    const { text } = mention.currentDraft()
    const step = historyStep({
      key: e.key,
      text,
      caret: el.selectionStart,
      singleLine: isSingleLine(el, text),
      prompts,
      at: at.current,
      show: (prompt) => fromWire(prompt).text,
    })
    if (!step) return false
    e.preventDefault()
    at.current = step.at
    mention.restore(fromWire(step.at ? prompts[step.at.index]! : ''), { quiet: true })
    return true
  }

  const stashHint = storageKey && readStash(storageKey) ? (
    <button
      type="button"
      aria-label="Restore stashed text"
      title={mention.isEmpty ? 'Bring the stashed text back' : 'Empty the box to bring the stashed text back'}
      onClick={stash}
      className="flex cursor-pointer items-center gap-1.5 self-start rounded-full px-2 py-0.5 text-[12px] text-ink-3 transition-colors duration-150 hover:bg-surface-2 hover:text-ink motion-reduce:transition-none"
    >
      Stashed
      <KeyboardShortcut modifier="⌘⇧" value="X" />
    </button>
  ) : null

  const zenRow = (
    <SwitchRow
      icon={<EyeOff size={13} className="shrink-0" />}
      label="Zen view"
      title="Hide tool steps in the transcript (Ctrl+Shift+O)"
      checked={zen}
      onChange={toggleZenTranscript}
    />
  )

  return { onKeyDown, stashHint, zenRow }
}
