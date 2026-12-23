import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { RuntimeBadge } from '@/components/sidebar/RuntimeBadge'
import { Button } from '@/components/ui/Button'
import { Modal } from '@/components/ui/Modal'
import { agentLabel } from '@/lib/agentLabel'
import { setSessionModel, type SessionModelChange } from '@/lib/api/sessions'
import type { Session } from '@/lib/api/types'
import { useAgentModelCatalog } from '@/lib/hooks/useAgentModelCatalog'
import {
  normalizeModelProvider,
  pendingThreadModelApplied,
  threadModelSelectionChanged,
} from '@/components/session/threadModelSelection'
import { keys } from '@/lib/query/keys'

type Draft = { agent: string; provider?: string; model?: string; effort?: string }

export function ThreadModelPicker({ session, running }: { session: Session; running: boolean }) {
  const current = session.runtime_ref?.agent?.trim() ?? ''
  const currentProvider = normalizeModelProvider(current, session.model_provider)
  const [draft, setDraft] = useState<Draft | null>(null)
  const [open, setOpen] = useState(false)
  const [saved, setSaved] = useState<Session | null>(null)
  const agent = draft?.agent || current
  const switchingAgent = agent !== current
  const provider = draft?.provider ?? (switchingAgent ? undefined : currentProvider)
  const switching = switchingAgent || (provider !== undefined && provider !== currentProvider)
  const catalog = useAgentModelCatalog({
    enabled: open,
    agent,
    provider,
    model: draft ? (draft.model ?? (switching ? undefined : session.model)) : session.model,
    effort: draft ? (draft.effort ?? session.reasoning_effort) : session.reasoning_effort,
  })
  const model = catalog.model
  const queryClient = useQueryClient()
  const change = useMutation({
    mutationFn: ({ sessionId, selection }: { sessionId: string; selection: SessionModelChange }) => setSessionModel(sessionId, selection),
    onSuccess: (updated) => {
      setSaved(updated)
      queryClient.setQueryData(keys.session(updated.id), updated)
      queryClient.invalidateQueries({ queryKey: keys.session(updated.id) })
    },
  })
  const close = () => { if (!change.isPending) setOpen(false) }
  const applied = pendingThreadModelApplied(saved, session)
  const confirmed = applied ? session : saved
  const next = confirmed?.next_model
  const baseline = session.next_model ?? { agent: current, model_provider: session.model_provider, model: session.model, reasoning_effort: session.reasoning_effort }
  const changed = threadModelSelectionChanged(baseline, { agent, provider: catalog.provider, model, effort: catalog.effort })
  const modelKnown = catalog.modelSuggestions.some((option) => option.value === model)
  const canConfirm = Boolean(changed && draft && model && catalog.modelsReady && modelKnown && !catalog.modelsError && !change.isPending)
  const updateDraft = (nextDraft: Draft) => {
    if (change.error) change.reset()
    setDraft(nextDraft)
  }
  const controlClass = 'mt-2 w-full rounded-control border border-border bg-surface-1 px-3 py-2.5 text-sm text-ink focus:outline-primary disabled:opacity-50'

  if (catalog.usingCloud || session.backend === 'cloud' || !current) {
    return <RuntimeBadge session={session} truncate />
  }
  return (
    <>
      <button type="button" aria-haspopup="dialog" aria-label="Change thread model" className="inline-flex min-w-0 cursor-pointer items-center gap-2 rounded-control px-2 py-1 hover:bg-surface-2 focus-visible:outline-primary" onClick={() => {
        const selected = session.next_model
        const initialAgent = selected?.agent ?? current
        setDraft({
          agent: initialAgent,
          provider: normalizeModelProvider(initialAgent, selected?.model_provider ?? session.model_provider),
          model: selected?.model ?? session.model,
          effort: selected?.reasoning_effort ?? session.reasoning_effort,
        })
        setSaved(null)
        change.reset()
        setOpen(true)
      }}>
        <RuntimeBadge session={session} truncate />
        {session.next_model ? <span className="truncate text-xs text-primary">Next: {session.next_model.model || agentLabel(session.next_model.agent)}</span> : null}
      </button>
      <Modal open={open} onClose={close} dismissible={!change.isPending} title={saved ? (next ? 'Model saved for the next turn' : 'Model changed') : 'Change the model for this thread'} size="lg"
        description={saved ? 'Your selection has been confirmed by the backend.' : 'Review the agent, provider and model before confirming. The conversation stays in this thread.'}
        footer={saved ? <Button variant="primary" onClick={close}>Done</Button> : <>
          <Button onClick={close} disabled={change.isPending}>Cancel</Button>
          <Button variant="primary" size="lg" disabled={!canConfirm} onClick={() => change.mutate({ sessionId: session.id, selection: { agent, model, model_provider: catalog.provider, reasoning_effort: catalog.effort } })}>
            {change.isPending ? 'Saving model…' : 'Confirm model change'}
          </Button>
        </>}
      >
        {saved ? <div role="status" className="space-y-4 py-4">
          <p className="break-words text-xl font-semibold text-ink">{next?.model || confirmed?.model || 'Agent default'}</p>
          <p className="text-sm text-ink-2">{agentLabel(next?.agent ?? confirmed?.runtime_ref?.agent ?? agent)}{(next?.model_provider ?? confirmed?.model_provider) ? ` · ${next?.model_provider ?? confirmed?.model_provider}` : ''}</p>
          <p className="text-sm leading-6 text-ink-2">{next ? 'The current reply will finish on its current model. Subsequent inputs will wait and use this selection. You can reopen this dialog to replace the pending selection.' : 'The next input will use this model. Your transcript and context are retained.'}</p>
        </div> : <div className="space-y-5">
          <p className="rounded-control bg-surface-2 px-4 py-3 text-sm leading-6 text-ink-2">{running ? 'A response is running. It will finish on its current model; this selection applies before the next turn.' : 'This selection applies to the next turn, including inputs already waiting in the queue.'}</p>
          <div className="grid gap-5 sm:grid-cols-2">
            <label className="text-sm font-medium text-ink">Agent
              <select aria-label="Agent" className={controlClass} value={agent} disabled={change.isPending || !catalog.ready} onChange={(event) => updateDraft({ agent: event.target.value, model: '', effort: '' })}>
                {catalog.agentOptions.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
              </select>
            </label>
            {catalog.providerOptions.length ? <label className="text-sm font-medium text-ink">Provider
              <select aria-label="Model provider" className={controlClass} value={catalog.provider} disabled={change.isPending} onChange={(event) => updateDraft({ agent, provider: event.target.value, model: '', effort: '' })}>
                {catalog.providerOptions.map((option) => <option key={option.value} value={option.value} disabled={!option.ready}>{option.label}{option.ready ? '' : ' — set up in Settings'}</option>)}
              </select>
            </label> : null}
            <label className="text-sm font-medium text-ink sm:col-span-2">Model
              <select aria-label="Model" className={controlClass} value={model} disabled={change.isPending || !catalog.modelsReady} onChange={(event) => updateDraft({ agent, provider: catalog.provider, model: event.target.value, effort: catalog.effort })}>
                {!catalog.modelsReady ? <option value="">Loading models…</option> : null}
                {catalog.modelsReady && model && !modelKnown ? <option value={model} disabled>{model} (current)</option> : null}
                {catalog.modelSuggestions.map((option) => <option key={option.value} value={option.value}>{option.label || option.value}</option>)}
              </select>
            </label>
            {catalog.effortOptions.length ? <label className="text-sm font-medium text-ink">Reasoning effort
              <select aria-label="Reasoning effort" className={controlClass} value={catalog.effort} disabled={change.isPending} onChange={(event) => updateDraft({ agent, provider: catalog.provider, model, effort: event.target.value })}>
                {catalog.effortOptions.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
              </select>
            </label> : null}
          </div>
          <p className="break-words text-sm text-ink-2">Selected: <span className="font-medium text-ink">{agentLabel(agent)} · {model || 'Choose a model'}{catalog.effort ? ` · ${catalog.effort}` : ''}</span></p>
          {catalog.modelsError || change.error ? <p role="alert" className="rounded-control bg-danger-soft px-4 py-3 text-sm text-danger">{change.error?.message ?? catalog.modelsError}</p> : null}
        </div>}
      </Modal>
    </>
  )
}
