import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import {
  fetchDICheckpoints, fetchDICheckpoint, forkDICheckpoint,
  resumeDICheckpoint, reconcileDIToolOp, exportDICheckpointURL,
} from '@/lib/api/dicoding'
import { apiFetch } from '@/lib/api/client'

export function RecoveryPanel({ onNotice }: { onNotice: (message: string) => void }) {
  const [selected, setSelected] = useState<string | null>(null)
  const checkpoints = useQuery({ queryKey: ['di-checkpoints'], queryFn: fetchDICheckpoints })
  return <section className="space-y-4">
    <div>
      <h2 className="text-sm font-semibold">Recovery & handoff history</h2>
      <p className="mt-1 text-xs text-ink-2">Inspect saved context and verify uncertain actions before continuing. Recovery does not transfer prior approvals.</p>
    </div>
    {checkpoints.isPending && <p className="text-sm text-ink-2">Loading checkpoints…</p>}
    {checkpoints.error && <p role="alert" className="text-sm text-danger">{String(checkpoints.error)}</p>}
    {checkpoints.data?.checkpoints.length === 0 && <p className="text-sm text-ink-2">No saved checkpoints yet. Provider handoffs create them automatically.</p>}
    <div className="grid gap-4 md:grid-cols-[minmax(180px,1fr)_minmax(0,2fr)]">
      <div className="space-y-2">
        {(checkpoints.data?.checkpoints ?? []).map((cp) => <button key={cp.session_id} type="button" aria-pressed={selected === cp.session_id} onClick={() => setSelected(cp.session_id)} className={`w-full rounded-lg border p-3 text-left text-xs ${selected === cp.session_id ? 'border-primary bg-surface-2' : 'border-border bg-panel'}`}>
          <span className="block break-words font-medium">{cp.title || cp.session_id}</span>
          <span className="mt-1 block text-ink-2">{cp.current_provider} · {cp.handoff_count} handoffs</span>
          {cp.paused && <span className="mt-1 block text-danger">Action review required</span>}
        </button>)}
      </div>
      {selected ? <CheckpointDetail key={selected} sessionId={selected} onNotice={onNotice} /> : <p className="text-xs text-ink-2">Select a checkpoint to inspect what transferred.</p>}
    </div>
  </section>
}

function CheckpointDetail({ sessionId, onNotice }: { sessionId: string; onNotice: (message: string) => void }) {
  const qc = useQueryClient()
  const [forked, setForked] = useState<string | null>(null)
  const checkpoint = useQuery({ queryKey: ['di-checkpoint', sessionId], queryFn: () => fetchDICheckpoint(sessionId) })
  const refresh = async () => {
    await Promise.all([
      qc.invalidateQueries({ queryKey: ['di-checkpoint', sessionId] }),
      qc.invalidateQueries({ queryKey: ['di-checkpoints'] }),
    ])
  }
  const onError = (err: Error) => onNotice(String(err))
  const resume = useMutation({ mutationFn: () => resumeDICheckpoint(sessionId), onError, onSuccess: async () => { onNotice('Continuation queued in the original thread.'); await refresh() } })
  const fork = useMutation({ mutationFn: () => forkDICheckpoint(sessionId), onError, onSuccess: (result) => { setForked(result.session_id); onNotice('Created a new continuation thread.') } })
  const reconcile = useMutation({ mutationFn: ({ id, outcome }: { id: string; outcome: 'done' | 'not_done' }) => reconcileDIToolOp(sessionId, id, outcome), onError, onSuccess: refresh })
  const download = useMutation({ mutationFn: async () => {
    const response = await apiFetch(exportDICheckpointURL(sessionId))
    if (!response.ok) throw new Error(`Export failed (${response.status})`)
    const url = URL.createObjectURL(await response.blob())
    const link = document.createElement('a')
    link.href = url
    link.download = 'handoff.md'
    link.click()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  }, onError })
  const cp = checkpoint.data
  if (checkpoint.error) return <p role="alert" className="text-sm text-danger">{String(checkpoint.error)}</p>
  if (!cp) return <p className="text-sm text-ink-2">Loading saved context…</p>
  const unresolved = (cp.pending_tool_ops ?? []).filter((op) => op.consequential && op.status !== 'completed' && !op.reconciled)
  const busy = resume.isPending || fork.isPending || reconcile.isPending
  return <div className="min-w-0 space-y-4 rounded-xl border border-border bg-panel p-4 text-xs">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h3 className="font-semibold">Saved context</h3>
      <Link className="underline" to="/sessions/$sessionId" params={{ sessionId }}>Open original thread</Link>
    </div>
    <p className="whitespace-pre-wrap break-words">{cp.original_objective || 'No objective recorded.'}</p>
    {cp.next_action && <p className="whitespace-pre-wrap break-words text-ink-2">Next: {cp.next_action}</p>}
    {cp.git_branch && <p className="break-all text-ink-2">Branch: {cp.git_branch}{cp.uncommitted_changes ? ' · uncommitted changes' : ''}</p>}
    {[['Completed', cp.completed_tasks], ['Remaining', cp.open_tasks], ['Changed files', cp.files_changed], ['Errors', cp.errors]] .map(([title, items]) => Array.isArray(items) && items.length > 0 && <details key={String(title)}><summary className="cursor-pointer">{title}</summary><ul className="mt-2 list-inside list-disc space-y-1">{items.map((item, i) => <li className="break-words" key={i}>{item}</li>)}</ul></details>)}
    {unresolved.length > 0 && <section className="space-y-3 rounded-lg border border-danger/40 p-3">
      <h4 className="font-semibold">Verify uncertain actions</h4>
      <p className="text-ink-2">Check the external system first. Marking an action “not done” permits the next agent to retry it.</p>
      {unresolved.map((op) => <div key={op.id} className="space-y-2">
        <pre className="overflow-auto whitespace-pre-wrap break-words">{op.command || op.tool}</pre>
        <div className="flex flex-wrap gap-2">
          <Button size="sm" disabled={busy} onClick={() => reconcile.mutate({ id: op.id, outcome: 'done' })}>Verified completed</Button>
          <Button size="sm" disabled={busy} onClick={() => reconcile.mutate({ id: op.id, outcome: 'not_done' })}>Verified not performed</Button>
        </div>
      </div>)}
    </section>}
    <details open><summary className="cursor-pointer font-medium">Handoff history ({cp.handoff_history?.length ?? 0})</summary>
      <ol className="mt-2 space-y-3">{(cp.handoff_history ?? []).map((entry, index) => <li key={`${entry.timestamp}-${index}`} className="border-l-2 border-border pl-3">
        <p>{entry.from_provider} → {entry.to_provider}</p>
        <p className="text-ink-2">{entry.timestamp} · {entry.reason}</p>
        <p className="mt-1 break-words text-ink-2">{entry.steps_executed?.join(' · ')}</p>
      </li>)}</ol>
    </details>
    <div className="flex flex-wrap gap-2">
      <Button size="sm" variant="primary" disabled={busy || unresolved.length > 0 || resume.isSuccess} onClick={() => resume.mutate()}>Resume thread</Button>
      <Button size="sm" disabled={busy || unresolved.length > 0 || !!forked} onClick={() => fork.mutate()}>Fork continuation</Button>
      <Button size="sm" variant="ghost" disabled={download.isPending} onClick={() => download.mutate()}>Export context</Button>
    </div>
    {forked && <Link className="block underline" to="/sessions/$sessionId" params={{ sessionId: forked }}>Open new continuation</Link>}
  </div>
}
