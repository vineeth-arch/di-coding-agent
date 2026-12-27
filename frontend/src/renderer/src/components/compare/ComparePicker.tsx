import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useEffect, useEffectEvent, useState } from 'react'
import { AgentModelControls, useNewThreadControls } from '@/components/session/useNewThreadControls'
import { Button } from '@/components/ui/Button'
import type { CreateSessionInput } from '@/lib/api/sessions'
import { comparisonsQuery, type CompareChoice } from './api'

export interface Pick {
  config: CreateSessionInput
  ready: boolean
}

export const choiceOf = ({ agent = '', model, model_provider, reasoning_effort }: CreateSessionInput): CompareChoice =>
  ({ agent, model, model_provider, reasoning_effort })

// One agent and model, chosen with the new chat page's own picker without
// changing what a single new chat remembers.
function Slot({ index, disabled, onPick }: { index: number; disabled: boolean; onPick: (index: number, pick: Pick) => void }) {
  const controls = useNewThreadControls({ detached: true })
  const [placed, setPlaced] = useState(false)
  // Later rows start on the next agent, so the choices differ from the start.
  const place = useEffectEvent(() => {
    setPlaced(true)
    if (index > 0) controls.selectRuntime(controls.agents[index % controls.agents.length])
  })
  useEffect(() => {
    if (!placed && controls.runtimeReady && controls.runtimeAvailable) place()
  }, [placed, controls.runtimeReady, controls.runtimeAvailable])
  const ready = controls.runtimeAvailable && controls.ready && !controls.reasoningBlocked
  const config = JSON.stringify(controls.sessionConfig())
  useEffect(() => {
    onPick(index, { config: JSON.parse(config) as CreateSessionInput, ready })
  }, [index, config, ready, onPick])
  return (
    <li className="flex items-center gap-2">
      <span className="w-14 shrink-0 text-[12px] text-ink-3">Model {index + 1}</span>
      <AgentModelControls controls={controls} placement="below" disabled={disabled} />
    </li>
  )
}

export function ComparePicker({ count, onCount, disabled, onPick }: {
  count: number
  onCount: (count: number) => void
  disabled: boolean
  onPick: (index: number, pick: Pick) => void
}) {
  const recent = useQuery(comparisonsQuery())
  return (
    <section aria-label="Compare models" className="mb-6 rounded-card bg-surface-2/60 p-3">
      <p className="text-[12px] text-ink-3">The same message goes to each model, each in its own worktree.</p>
      <ul className="mt-2 flex flex-col gap-1">
        {Array.from({ length: count }, (_, index) => <Slot key={index} index={index} disabled={disabled} onPick={onPick} />)}
      </ul>
      <Button size="sm" className="mt-1" disabled={disabled} onClick={() => onCount(count === 2 ? 3 : 2)}>
        {count === 2 ? 'Add a third model' : 'Remove the third model'}
      </Button>
      {recent.data?.length ? (
        <details className="mt-1 text-[12px] text-ink-2">
          <summary className="cursor-pointer px-2.5">Recent comparisons</summary>
          <ul className="max-h-32 overflow-y-auto px-2.5 pt-1">
            {recent.data.map((item) => (
              <li key={item.id}>
                <Link to="/compare/$compareId" params={{ compareId: item.id }} className="link-line block truncate py-0.5">
                  {item.prompt || 'Sent without text'}
                </Link>
              </li>
            ))}
          </ul>
        </details>
      ) : null}
    </section>
  )
}
