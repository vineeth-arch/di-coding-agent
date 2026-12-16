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
export function ThreadModelPicker({ session, running }: { session: Session; running: boolean }) {
  const current = session.runtime_ref?.agent?.trim() ?? ''
  const [pending, setPending] = useState('')
  const switching = pending !== '' && pending !== current
  const catalog = useAgentModelCatalog({
    agent: switching ? pending : current,
    provider: switching ? undefined : session.model_provider,
    model: switching ? undefined : session.model,
    effort: switching ? undefined : session.reasoning_effort,
  })
  const queryClient = useQueryClient()
  const toast = useToast()
  const change = useMutation({
    mutationFn: (selection: { model: string; effort: string }) => setSessionModel(session.id, {
      agent: switching ? pending : current,
      model: selection.model,
      ...(!switching && session.model_provider ? { model_provider: session.model_provider } : {}),
      ...(selection.effort ? { reasoning_effort: selection.effort } : {}),
    }),
    onSuccess: () => {
      setPending('')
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
          value: switching ? pending : current,
          options: catalog.agentOptions.map((option) => option.value),
          onChange: setPending,
        }}
        onChange={(selection) => change.mutate(selection)}
      />
      {switching ? (
        <span className="flex min-w-0 items-center gap-1.5 text-[12px] text-ink-3">
          <span className="truncate">Switches to {agentLabel(pending)}; context is handed over.</span>
          <button type="button" className="shrink-0 cursor-pointer text-ink-2 hover:text-ink" onClick={() => setPending('')}>Cancel</button>
        </span>
      ) : null}
    </span>
  )
}
