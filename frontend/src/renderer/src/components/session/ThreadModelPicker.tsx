import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { ModelSelect } from '@/components/session/ModelSelect'
import { RuntimeBadge } from '@/components/sidebar/RuntimeBadge'
import { useToast } from '@/components/ui/toast'
import { agentLabel } from '@/lib/agentLabel'
import { setSessionModel } from '@/lib/api/sessions'
import { ApiError } from '@/lib/api/response'
import type { Session } from '@/lib/api/types'
import { useAgentModelCatalog } from '@/lib/hooks/useAgentModelCatalog'
import { pickerEffortOptions } from '@/lib/modelPicker'
import { keys } from '@/lib/query/keys'

// The header chip of an existing thread: switches model and reasoning effort in
// place, or moves the thread to another agent (the backend hands context over).
// Picks are a draft (agent, then model, then effort); nothing reaches the
// backend until the user confirms with Apply.
type Draft = { agent: string; model?: string; effort?: string }

export function ThreadModelPicker({ session, running }: { session: Session; running: boolean }) {
  const current = session.runtime_ref?.agent?.trim() ?? ''
  const [draft, setDraft] = useState<Draft | null>(null)
  const agent = draft?.agent || current
  const switching = agent !== current
  const catalog = useAgentModelCatalog({
    agent,
    provider: switching ? undefined : session.model_provider,
    model: draft ? (draft.model ?? (switching ? undefined : session.model)) : session.model,
    effort: draft ? (draft.effort ?? session.reasoning_effort) : session.reasoning_effort,
  })
  const dirty = draft !== null
  const queryClient = useQueryClient()
  const toast = useToast()
  const change = useMutation({
    mutationFn: (selection: { model: string; effort: string }) => setSessionModel(session.id, {
      agent,
      model: selection.model,
      ...(!switching && session.model_provider ? { model_provider: session.model_provider } : {}),
      ...(selection.effort ? { reasoning_effort: selection.effort } : {}),
    }),
    onSuccess: () => {
      setDraft(null)
      queryClient.invalidateQueries({ queryKey: keys.session(session.id) })
    },
    onError: (error) => toast(error instanceof ApiError && error.status === 409 ? 'Wait for the current reply to finish' : error.message, 'danger'),
  })

  if (catalog.usingCloud || session.backend === 'cloud' || !current || catalog.agentOptions.length === 0) {
    return <RuntimeBadge session={session} truncate />
  }
  return (
    <span className="inline-flex min-w-0 items-center gap-2" title={running ? 'Wait for the current reply to finish' : undefined}>
      <ModelSelect
        value={catalog.model}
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
          onChange: (next) => setDraft({ agent: next, effort: draft?.effort ?? catalog.effort }),
        }}
        onChange={(selection) => setDraft({ agent, model: selection.model, effort: selection.effort })}
      />
      {dirty ? (
        <span className="flex min-w-0 items-center gap-1.5 text-[12px] text-ink-3">
          <span className="truncate">
            {switching ? `Switch to ${agentLabel(agent)} (context handed over)` : 'Apply'} {catalog.model}{catalog.effort ? ` · ${catalog.effort}` : ''}?
          </span>
          <button
            type="button"
            className="shrink-0 cursor-pointer font-medium text-ink hover:text-primary disabled:opacity-50"
            disabled={running || change.isPending || !catalog.model}
            onClick={() => change.mutate({ model: catalog.model, effort: catalog.effort })}
          >
            {change.isPending ? 'Applying…' : 'Confirm'}
          </button>
          <button type="button" className="shrink-0 cursor-pointer text-ink-2 hover:text-ink" onClick={() => setDraft(null)}>Cancel</button>
        </span>
      ) : null}
    </span>
  )
}
