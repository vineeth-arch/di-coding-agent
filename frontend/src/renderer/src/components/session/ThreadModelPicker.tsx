import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { ModelSelect } from '@/components/session/ModelSelect'
import { RuntimeBadge } from '@/components/sidebar/RuntimeBadge'
import { useToast } from '@/components/ui/toast'
import { agentLabel } from '@/lib/agentLabel'
import { setSessionModel } from '@/lib/api/sessions'
import type { Session } from '@/lib/api/types'
import { useAgentModelCatalog } from '@/lib/hooks/useAgentModelCatalog'
import { pickerEffortOptions } from '@/lib/modelPicker'
import { keys } from '@/lib/query/keys'

// The header chip of an existing thread: switches model and reasoning effort in
// place, or moves the thread to another agent (the backend hands context over).
// Picks are a draft (agent, then model, then effort); nothing reaches the
// backend until the user confirms with Apply.
type Draft = { agent: string; provider?: string; model?: string; effort?: string }

export function ThreadModelPicker({ session, running }: { session: Session; running: boolean }) {
  const current = session.runtime_ref?.agent?.trim() ?? ''
  const [draft, setDraft] = useState<Draft | null>(null)
  const agent = draft?.agent || current
  const switchingAgent = agent !== current
  const provider = draft?.provider ?? (switchingAgent ? undefined : session.model_provider)
  const switching = switchingAgent || (provider !== undefined && provider !== session.model_provider)
  const catalog = useAgentModelCatalog({
    agent,
    provider,
    model: draft ? (draft.model ?? (switching ? undefined : session.model)) : session.model,
    effort: draft ? (draft.effort ?? session.reasoning_effort) : session.reasoning_effort,
  })
  const model = catalog.model
  const dirty = draft !== null
  const queryClient = useQueryClient()
  const toast = useToast()
  const change = useMutation({
    mutationFn: (selection: { model: string; effort: string }) => setSessionModel(session.id, {
      agent,
      model: selection.model,
      ...(catalog.provider ? { model_provider: catalog.provider } : {}),
      ...(selection.effort ? { reasoning_effort: selection.effort } : {}),
    }),
    onSuccess: () => {
      setDraft(null)
      queryClient.invalidateQueries({ queryKey: keys.session(session.id) })
    },
    onError: (error) => toast(error.message, 'danger'),
  })

  if (catalog.usingCloud || session.backend === 'cloud' || !current || catalog.agentOptions.length === 0) {
    return <RuntimeBadge session={session} truncate />
  }
  return (
    <span className="inline-flex min-w-0 items-center gap-2" title={running ? 'Wait for the current reply to finish' : undefined}>
      {catalog.providerOptions.length > 0 ? (
        <select
          aria-label="Model provider"
          value={catalog.provider}
          disabled={running || change.isPending}
          className="max-w-36 rounded-control border border-border bg-surface-1 px-2 py-1 text-[12px] text-ink disabled:opacity-50"
          onChange={(event) => setDraft({ agent, provider: event.target.value, model: '', effort: '' })}
        >
          {catalog.providerOptions.map((option) => (
            <option key={option.value} value={option.value} disabled={!option.ready}>
              {option.label}{option.ready ? '' : ' — set up in Settings'}
            </option>
          ))}
        </select>
      ) : null}
      <ModelSelect
        value={model}
        effort={catalog.effort}
        suggestions={catalog.modelSuggestions}
        effortOptions={pickerEffortOptions(catalog.effortOptions)}
        loading={catalog.loading}
        disabled={running || change.isPending}
        placement="below"
        agent={{
          value: agent,
          options: catalog.agentOptions.map((option) => option.value),
          // Keep the chosen effort across agents; the catalog clamps it if unsupported.
          onChange: (next) => setDraft({ agent: next, model: '', effort: draft?.effort ?? catalog.effort }),
        }}
        onChange={(selection) => setDraft({ agent, provider: catalog.provider, model: selection.model, effort: selection.effort })}
      />
      {catalog.modelsError ? <span role="alert" className="max-w-64 text-[12px] text-ink-3">{catalog.modelsError}</span> : null}
      {dirty ? (
        <span className="flex min-w-0 items-center gap-1.5 text-[12px] text-ink-3">
          <span className="truncate">
            {switching ? `Switch to ${agentLabel(agent)} (context handed over)` : 'Apply'} {model}{catalog.effort ? ` · ${catalog.effort}` : ''}?
          </span>
          <button
            type="button"
            className="shrink-0 cursor-pointer font-medium text-ink hover:text-primary disabled:opacity-50"
            disabled={running || change.isPending || !model || !catalog.modelsReady}
            onClick={() => change.mutate({ model, effort: catalog.effort })}
          >
            {change.isPending ? 'Applying…' : 'Confirm'}
          </button>
          <button type="button" disabled={change.isPending} className="shrink-0 cursor-pointer text-ink-2 hover:text-ink" onClick={() => setDraft(null)}>Cancel</button>
        </span>
      ) : null}
    </span>
  )
}
