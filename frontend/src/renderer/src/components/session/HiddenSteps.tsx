import { useState, type ReactNode } from 'react'
import { DisclosureTrigger } from '@/components/ui/DisclosureTrigger'
import { useZenTranscript } from './composerKeys'

/** Zen view: the rows to render, and the line that opens the hidden ones. */
export function useHiddenSteps<T>(rows: T[], keep: (row: T) => boolean, findActive: boolean): { shown: T[]; line: ReactNode } {
  const zen = useZenTranscript()
  const [open, setOpen] = useState(false)
  // A find in the page must be able to land on any row.
  const kept = zen && !findActive ? rows.filter(keep) : rows
  const hidden = rows.length - kept.length
  if (!hidden) return { shown: rows, line: null }
  return {
    shown: open ? rows : kept,
    line: (
      <DisclosureTrigger
        label={`${hidden} ${hidden === 1 ? 'step' : 'steps'} hidden`}
        open={open}
        onClick={() => setOpen((value) => !value)}
        className="self-start tabular-nums"
      />
    ),
  }
}
