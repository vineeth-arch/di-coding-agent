import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { CircleAlert, CircleCheck, LoaderCircle } from 'lucide-react'
import { useEffect, useState } from 'react'
import { RuntimeBadge } from '@/components/sidebar/RuntimeBadge'
import { Button } from '@/components/ui/Button'
import { Modal } from '@/components/ui/Modal'
import { agentLabel } from '@/lib/agentLabel'
import { preflightSessionModel, setSessionModel, type SessionModelChange } from '@/lib/api/sessions'
import type { Session } from '@/lib/api/types'
import { useAgentModelCatalog } from '@/lib/hooks/useAgentModelCatalog'
import {
  cancelPendingPayload,
  canConfirmModelChange,
  isLocalModelProvider,
  modelChangeResult,
  normalizeModelProvider,
  preflightState,
  threadModelSelectionChanged,
} from '@/components/session/threadModelSelection'
import { keys } from '@/lib/query/keys'

type Draft = { agent: string; provider?: string; model?: string; effort?: string }
type ChangeVars = { sessionId: string; selection: SessionModelChange; previous: { model?: string; agent: string } }

export function ThreadModelPicker({ session, running }: { session: Session; running: boolean }) {
  const current = session.runtime_ref?.agent?.trim() ?? ''
  const currentProvider = normalizeModelProvider(current, session.model_provider)
  const [draft, setDraft] = useState<Draft | null>(null)
  const [open, setOpen] = useState(false)
  const [handoverOnly, setHandoverOnly] = useState(false)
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
  const store = (updated: Session) => {
    queryClient.setQueryData(keys.session(updated.id), updated)
    queryClient.invalidateQueries({ queryKey: keys.session(updated.id) })
  }
  const change = useMutation({
    mutationFn: ({ sessionId, selection }: ChangeVars) => setSessionModel(sessionId, selection),
    onSuccess: store,
  })
  const cancelPending = useMutation({
    mutationFn: () => setSessionModel(session.id, cancelPendingPayload(session)),
    onSuccess: store,
  })
  const inFlight = change.isPending
  const close = () => { if (!change.isPending) setOpen(false) }
  const baseline = session.next_model ?? { agent: current, model_provider: session.model_provider, model: session.model, reasoning_effort: session.reasoning_effort }
  const changed = (switchingAgent && handoverOnly !== Boolean(session.next_model?.handover_only)) || threadModelSelectionChanged(baseline, { agent, provider: catalog.provider, model, effort: catalog.effort })
  const modelKnown = catalog.modelSuggestions.some((option) => option.value === model)
  const selectionReady = Boolean(draft && model && catalog.modelsReady && modelKnown && !catalog.modelsError)
  const selection: SessionModelChange = { agent, model, model_provider: catalog.provider, reasoning_effort: catalog.effort, handover_only: switchingAgent && handoverOnly }

  // Debounce the selection so rapid changes trigger a single preflight.
  const selectionKey = JSON.stringify(selection)
  const [debouncedKey, setDebouncedKey] = useState(selectionKey)
  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedKey(selectionKey), 300)
    return () => window.clearTimeout(timer)
  }, [selectionKey])
  const settled = debouncedKey === selectionKey
  const showForm = !change.isPending && !change.isSuccess && !change.isError
  const preflight = useQuery({
    queryKey: ['session-model-preflight', session.id, debouncedKey],
    queryFn: () => preflightSessionModel(session.id, JSON.parse(debouncedKey) as SessionModelChange),
    enabled: open && showForm && selectionReady && settled,
    staleTime: 0,
    gcTime: 0,
    retry: false,
  })
  const checking = selectionReady && showForm && (!settled || preflight.isFetching)
  const preflightResult = settled && !preflight.isFetching ? preflight.data : undefined
  const status = preflightState(checking, preflightResult)
  const canConfirm = canConfirmModelChange({ changed, preflight: preflightResult, checking, inFlight, selectionReady })
  const result = change.isSuccess || change.isError
    ? modelChangeResult(change.data, change.error, change.variables?.previous ?? { model: session.model, agent: current })
    : null
  // Reachability only applies to the provider the preflight was run for.
  const localOnline = isLocalModelProvider(catalog.provider) && preflightResult && (!preflightResult.provider || preflightResult.provider === catalog.provider)
    ? preflightResult.reachable
    : undefined
  const updateDraft = (nextDraft: Draft) => {
    if (change.isError) change.reset()
    setDraft(nextDraft)
  }
  const controlClass = 'mt-2 w-full rounded-control border border-border bg-surface-1 px-3 py-2.5 text-sm text-ink focus:outline-primary disabled:opacity-50'

  if (catalog.usingCloud || session.backend === 'cloud' || !current) {
    return <RuntimeBadge session={session} truncate />
  }
  const reachDot = (online: boolean | undefined) => online === undefined ? null : (
    <span role="img" aria-label={online ? 'Provider online' : 'Provider offline'} title={online ? 'Online' : 'Offline'} className={`inline-block size-2 rounded-full ${online ? 'bg-ok' : 'bg-danger'}`} />
  )
  return (
    <>
      <button type="button" aria-haspopup="dialog" aria-label="Change thread model" className="inline-flex min-w-0 cursor-pointer items-center gap-2 rounded-control px-2 py-1 hover:bg-surface-2 focus-visible:outline-primary" onClick={() => {
        const selected = session.next_model
        setHandoverOnly(Boolean(selected?.handover_only))
        const initialAgent = selected?.agent ?? current
        setDraft({
          agent: initialAgent,
          provider: normalizeModelProvider(initialAgent, selected?.model_provider ?? session.model_provider),
          model: selected?.model ?? session.model,
          effort: selected?.reasoning_effort ?? session.reasoning_effort,
        })
        change.reset()
        setOpen(true)
      }}>
        <RuntimeBadge session={session} truncate />
      </button>
      {session.next_model ? (
        <span className="inline-flex min-w-0 items-center gap-1.5 text-xs text-primary">
          <span className="truncate">Next: {session.next_model.model || agentLabel(session.next_model.agent)}</span>
          <button type="button" aria-label="Cancel pending model change" disabled={cancelPending.isPending} className="shrink-0 cursor-pointer rounded-control px-1.5 py-0.5 text-ink-2 hover:bg-surface-2 hover:text-ink focus-visible:outline-primary disabled:opacity-50" onClick={() => cancelPending.mutate()}>
            {cancelPending.isPending ? 'Cancelling…' : 'Cancel'}
          </button>
        </span>
      ) : null}
      <Modal open={open} onClose={close} dismissible={!inFlight} size="screen" title="Change model"
        description={<>Current: <span className="font-medium text-ink">{session.model || agentLabel(current)}</span> · {agentLabel(current)}</>}
        footer={result ? <>
          {result.kind === 'error' ? <Button onClick={close}>Cancel</Button> : <span />}
          {result.kind === 'error'
            ? <Button variant="primary" size="lg" onClick={() => change.variables && change.mutate(change.variables)}>Retry</Button>
            : <Button variant="primary" size="lg" onClick={close}>Done</Button>}
        </> : <>
          <Button onClick={close} disabled={inFlight}>Cancel</Button>
          <Button variant="primary" size="lg" disabled={!canConfirm} onClick={() => change.mutate({ sessionId: session.id, selection, previous: { model: session.model, agent: current } })}>
            {inFlight ? 'Switching…' : 'Confirm model change'}
          </Button>
        </>}
      >
        {inFlight ? <div role="status" className="flex flex-col items-center gap-4 py-24 text-center">
          <LoaderCircle size={28} className="animate-spin text-ink-3" aria-hidden />
          <p className="text-lg font-semibold text-ink">Switching…</p>
          <p className="text-sm text-ink-2">{agentLabel(agent)} · {model}</p>
        </div> : result ? <div role={result.kind === 'error' ? 'alert' : 'status'} className="space-y-3 py-16 text-center">
          {result.kind === 'error'
            ? <CircleAlert size={28} className="mx-auto text-danger" aria-hidden />
            : <CircleCheck size={28} className="mx-auto text-ok" aria-hidden />}
          <p className="break-words text-lg font-semibold text-ink">
            {result.kind === 'applied' ? `Applied — your next message uses ${result.model}` : null}
            {result.kind === 'queued' ? `Queued — the current reply finishes on ${result.previousModel}; your next message uses ${result.model}` : null}
            {result.kind === 'error' ? 'Couldn’t change the model' : null}
          </p>
          {result.kind === 'error' ? <p className="text-sm text-danger">{result.message}</p> : null}
        </div> : <div className="space-y-5">
          <p className="rounded-control bg-surface-2 px-4 py-3 text-sm leading-6 text-ink-2">{running ? 'A response is running. It will finish on its current model; this selection applies before the next turn.' : 'This selection applies to the next turn. Your transcript stays in this thread.'}</p>
          <div className="grid gap-5 sm:grid-cols-2">
            <label className="text-sm font-medium text-ink">Agent
              <select aria-label="Agent" className={controlClass} value={agent} disabled={!catalog.ready} onChange={(event) => updateDraft({ agent: event.target.value, model: '', effort: '' })}>
                {catalog.agentOptions.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
              </select>
            </label>
            {catalog.providerOptions.length ? <label className="text-sm font-medium text-ink">
              <span className="inline-flex items-center gap-2">Provider {isLocalModelProvider(catalog.provider) ? reachDot(localOnline) : null}</span>
              <select aria-label="Model provider" className={controlClass} value={catalog.provider} onChange={(event) => updateDraft({ agent, provider: event.target.value, model: '', effort: '' })}>
                {catalog.providerOptions.map((option) => {
                  const online = option.value === catalog.provider && localOnline !== undefined ? (localOnline ? ' ● online' : ' ● offline') : ''
                  return <option key={option.value} value={option.value} disabled={!option.ready}>{option.label}{online}{option.ready ? '' : ' — set up in Settings'}</option>
                })}
              </select>
            </label> : null}
            <label className="text-sm font-medium text-ink sm:col-span-2">Model
              <select aria-label="Model" className={controlClass} value={model} disabled={!catalog.modelsReady} onChange={(event) => updateDraft({ agent, provider: catalog.provider, model: event.target.value, effort: catalog.effort })}>
                {!catalog.modelsReady ? <option value="">Loading models…</option> : null}
                {catalog.modelsReady && model && !modelKnown ? <option value={model} disabled>{model} (current)</option> : null}
                {catalog.modelSuggestions.map((option) => <option key={option.value} value={option.value}>{option.label || option.value}</option>)}
              </select>
            </label>
            {catalog.effortOptions.length ? <label className="text-sm font-medium text-ink">Reasoning effort
              <select aria-label="Reasoning effort" className={controlClass} value={catalog.effort} onChange={(event) => updateDraft({ agent, provider: catalog.provider, model, effort: event.target.value })}>
                {catalog.effortOptions.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
              </select>
            </label> : null}
          </div>
          {switchingAgent ? <label className="flex items-center gap-2 text-sm text-ink">
            <input type="checkbox" checked={handoverOnly} onChange={(event) => setHandoverOnly(event.target.checked)} />
            Handover only <span className="text-ink-2">Send work state without conversation history.</span>
          </label> : null}
          <p className="break-words text-sm text-ink-2">Selected: <span className="font-medium text-ink">{agentLabel(agent)} · {model || 'Choose a model'}{catalog.effort ? ` · ${catalog.effort}` : ''}</span></p>
          {catalog.modelsError ? <p role="alert" className="rounded-control bg-danger-soft px-4 py-3 text-sm text-danger">{catalog.modelsError}</p> : null}
          {changed && selectionReady ? <div aria-live="polite" className="rounded-control border border-border px-4 py-3 text-sm">
            {status === 'checking' || status === 'idle' ? <p className="flex items-center gap-2 text-ink-2"><LoaderCircle size={14} className="animate-spin" aria-hidden />Checking…</p> : null}
            {status === 'ready' ? <p className="flex items-center gap-2 text-ok"><CircleCheck size={14} aria-hidden />Ready</p> : null}
            {status === 'blocked' ? <div className="space-y-1 text-danger">
              <p className="flex items-center gap-2 font-medium"><CircleAlert size={14} aria-hidden />Blocked</p>
              {preflightResult?.reason ? <p>{preflightResult.reason}</p> : null}
              {preflightResult?.fix ? <p className="text-ink-2">Fix: {preflightResult.fix}</p> : null}
            </div> : null}
            {preflight.isError && !preflight.isFetching ? <p role="alert" className="text-danger">Couldn’t check this model: {preflight.error.message}</p> : null}
            {status !== 'checking' ? <Button size="sm" className="mt-2" onClick={() => preflight.refetch()}>Recheck</Button> : null}
          </div> : null}
        </div>}
      </Modal>
    </>
  )
}
