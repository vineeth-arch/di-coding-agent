import { useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import { useReducer, useState } from 'react'
import { MessageMarkdown } from '@/components/session/MessageMarkdown'
import { Button } from '@/components/ui/Button'
import { Modal } from '@/components/ui/Modal'
import { useToast } from '@/components/ui/toast'
import { agentLabel } from '@/lib/agentLabel'
import { getSessionMessagesPage, setSessionArchived, setSessionMark } from '@/lib/api/sessions'
import { sessionRepoChangesQuery } from '@/lib/api/threadRepo'
import { formatDuration } from '@/lib/format/time'
import { formatTokens } from '@/lib/format/tokens'
import { invalidateSessionLists } from '@/lib/query/invalidate'
import { totalUsageTokens } from '@/lib/usageDaily'
import { comparisonQuery, keepComparisonThread, type CompareChoice } from './api'
import { columnState, finalReply, keepPlan, STATE_LABELS, type Column } from './model'
import { heldSubmission, isStarting, startChoice } from './start'

const choiceName = (choice: CompareChoice) =>
  [agentLabel(choice.agent), choice.model].filter(Boolean).join(' · ')

const STATE_CLASS: Partial<Record<Column['state'], string>> = {
  running: 'bg-ink/[0.06] text-running',
  needs_you: 'bg-primary-soft text-primary',
  failed: 'bg-danger-soft text-danger',
}

export function ComparisonView({ compareId, onOpen }: { compareId: string; onOpen: (threadId: string) => void }) {
  const queryClient = useQueryClient()
  const toast = useToast()
  const [, redraw] = useReducer((n: number) => n + 1, 0)
  const [confirming, setConfirming] = useState<number>()
  const [keeping, setKeeping] = useState(false)
  const record = useQuery({
    ...comparisonQuery(compareId),
    refetchInterval: (query) =>
      query.state.data?.choices.some((choice) => !choice.thread_id && !choice.error) ? 2000 : false,
  })
  const choices = record.data?.choices ?? []
  const live = (choice: CompareChoice) => Boolean(choice.thread_id) && !choice.deleted
  const threads = useQueries({
    queries: choices.map((choice) => ({
      queryKey: ['di-compare', 'thread', choice.thread_id ?? ''],
      queryFn: ({ signal }: { signal: AbortSignal }) => getSessionMessagesPage(choice.thread_id!, undefined, signal),
      enabled: live(choice),
      refetchInterval: 3000,
    })),
  })
  const changes = useQueries({
    queries: choices.map((choice) => ({
      ...sessionRepoChangesQuery(choice.thread_id ?? ''),
      enabled: live(choice),
      refetchInterval: 10_000,
    })),
  })

  if (record.isError) {
    return <p role="alert" className="p-6 text-[13px] text-danger">Couldn’t load this comparison: {record.error.message}</p>
  }
  if (!record.data) return <p className="p-6 text-[13px] text-ink-3">Loading comparison…</p>

  const columns: Column[] = choices.map((choice, index) => ({
    choice,
    name: choiceName(choice),
    state: columnState(choice, threads[index].data, isStarting(compareId, index)),
    changedFiles: changes[index].data?.files.length,
  }))
  const archived = (index: number) => Boolean(threads[index].data?.session.archived)
  // Once the others are archived there is nothing left for the kept one to do.
  const canKeep = (index: number) => columns[index].state === 'done' && columns.length > 1 && !archived(index) &&
    !(record.data.kept_thread_id === choices[index].thread_id &&
      columns.every(({ choice }, other) => other === index || !live(choice) || archived(other)))
  const plan = confirming === undefined ? undefined : keepPlan(columns, confirming)

  const retry = async (index: number) => {
    const started = startChoice(compareId, index)
    redraw()
    try {
      await started
    } catch (error) {
      toast(`Couldn't start ${columns[index].name}: ${(error as Error).message}`, 'danger')
    }
    await queryClient.invalidateQueries({ queryKey: comparisonQuery(compareId).queryKey })
    redraw()
  }

  const keep = async (index: number) => {
    const kept = columns[index].choice.thread_id!
    setKeeping(true)
    try {
      await setSessionMark(kept, 'done')
      await keepComparisonThread(compareId, kept)
      for (const id of keepPlan(columns, index).archive) await setSessionArchived(id, true)
      setConfirming(undefined)
    } catch (error) {
      toast(`Couldn't finish keeping this one: ${(error as Error).message}`, 'danger')
    }
    setKeeping(false)
    invalidateSessionLists(queryClient, { session: kept })
    await queryClient.invalidateQueries({ queryKey: ['di-compare'] })
  }

  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto flex max-w-6xl flex-col gap-4 px-4 py-5">
        <header>
          <h1 className="text-[15px] font-medium text-ink">Model comparison</h1>
          <p className="mt-0.5 line-clamp-2 text-[13px] text-ink-2">{record.data.prompt || 'Sent without text'}</p>
        </header>
        {/* Columns wrap into a stack when the window is narrow; each is labelled. */}
        <div className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,18rem),1fr))] items-start gap-3">
          {columns.map((column, index) => {
            const { choice, state, name } = column
            const data = threads[index].data
            const reply = choice.thread_id && data ? finalReply(choice.thread_id, data) : undefined
            const diff = changes[index].data
            const tokens = data?.session.usage ? totalUsageTokens(data.session.usage) : 0
            const end = state === 'running' || state === 'needs_you' ? Date.now() : Date.parse(reply?.at ?? data?.session.updated_at ?? '')
            const took = data ? end - Date.parse(data.session.created_at) : NaN
            return (
              <section key={index} aria-label={name} className="flex min-w-0 flex-col gap-2 rounded-card bg-surface-2/60 p-3">
                <div className="flex items-start justify-between gap-2">
                  <h2 className="min-w-0 break-words text-[13px] font-medium text-ink">{name}</h2>
                  <span role="status" className={`shrink-0 rounded-full px-2 py-0.5 text-[12px] ${STATE_CLASS[state] ?? 'bg-ink/[0.06] text-ink-2'}`}>
                    {STATE_LABELS[state]}
                  </span>
                </div>
                <p className="text-[12px] text-ink-3">
                  {[
                    Number.isFinite(took) && took >= 0 ? formatDuration(took) : '',
                    tokens ? `${formatTokens(tokens)} tokens` : '',
                    record.data.kept_thread_id && record.data.kept_thread_id === choice.thread_id ? 'Kept' : '',
                    data?.session.archived ? 'Archived' : '',
                  ].filter(Boolean).join(' · ')}
                </p>
                {choice.error && !choice.thread_id ? <p role="alert" className="break-words text-[13px] text-danger">{choice.error}</p> : null}
                {diff ? (
                  <details className="text-[12px] text-ink-2">
                    <summary className="cursor-pointer">
                      {diff.files.length} changed {diff.files.length === 1 ? 'file' : 'files'} · +{diff.total_added} −{diff.total_deleted}
                    </summary>
                    <ul className="mt-1">
                      {diff.files.map((file) => (
                        <li key={file.path} className="flex gap-2">
                          <span className="min-w-0 flex-1 break-all">{file.path}</span>
                          <span className="shrink-0">+{file.added} −{file.deleted}</span>
                        </li>
                      ))}
                    </ul>
                  </details>
                ) : null}
                {reply ? (
                  <div tabIndex={0} aria-label={`Reply from ${name}`} className="max-h-[50vh] min-w-0 overflow-auto text-[13px]">
                    <MessageMarkdown text={reply.text} />
                  </div>
                ) : null}
                <div className="flex flex-wrap gap-1">
                  {state === 'needs_you' ? <Button size="sm" variant="primary" onClick={() => onOpen(choice.thread_id!)}>Answer in chat</Button> : null}
                  {live(choice) ? <Button size="sm" variant="soft" onClick={() => onOpen(choice.thread_id!)}>Open chat</Button> : null}
                  {canKeep(index) ? <Button size="sm" variant="soft" onClick={() => setConfirming(index)}>Keep this one</Button> : null}
                  {!choice.thread_id && state !== 'starting' ? (
                    heldSubmission(compareId)
                      ? <Button size="sm" variant="soft" onClick={() => void retry(index)}>Retry</Button>
                      : <p className="text-[12px] text-ink-3">The message is no longer held here. Start a new comparison.</p>
                  ) : null}
                </div>
              </section>
            )
          })}
        </div>
      </div>
      <Modal
        open={plan !== undefined}
        onClose={() => setConfirming(undefined)}
        title={confirming === undefined ? 'Keep this one' : `Keep ${columns[confirming].name}?`}
        dismissible={!keeping}
        footer={<>
          <Button onClick={() => setConfirming(undefined)} disabled={keeping}>Cancel</Button>
          <Button variant="primary" onClick={() => void keep(confirming!)} disabled={keeping}>Keep and archive</Button>
        </>}
      >
        <div className="flex flex-col gap-2 text-[13px] text-ink-2">
          <p>Its chat is marked Done. Nothing is merged. These chats are archived:</p>
          <ul className="list-disc pl-5 text-ink">
            {plan?.lines.map((line) => <li key={line}>{line}</li>)}
          </ul>
          <p>An archived chat’s worktree folder is removed later, usually within two hours. Uncommitted changes are first committed to its jaz/ branch, without commit hooks.</p>
          <p>Files Git ignores, such as build output and local env files, are deleted with the folder.</p>
          <p>A folder with both, or one Git cannot tidy safely, stays on disk. A chat still working carries on until it finishes.</p>
        </div>
      </Modal>
    </div>
  )
}
