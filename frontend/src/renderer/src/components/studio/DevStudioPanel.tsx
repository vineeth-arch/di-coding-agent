import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { CheckCircle2, Shield, Sparkles } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import {
  activateDIProposal,
  approveDIProposal,
  collectDIProposal,
  fetchDIDevStudio,
  proposeDIImprovement,
  rollbackDIProposal,
  setDIDevStudioRepo,
} from '@/lib/api/dicoding'

export function DevStudioPanel({ onNotice }: { onNotice: (msg: string) => void }) {
  const qc = useQueryClient()
  const [description, setDescription] = useState('')
  const [agent, setAgent] = useState('codex')
  const [repoDir, setRepoDir] = useState('')
  const { data, error } = useQuery({ queryKey: ['di-devstudio'], queryFn: fetchDIDevStudio, refetchInterval: 5000 })
  const refresh = () => qc.invalidateQueries({ queryKey: ['di-devstudio'] })
  const onError = (err: Error) => onNotice(String(err))
  const collectMut = useMutation({ mutationFn: collectDIProposal, onSuccess: refresh, onError })
  const activateMut = useMutation({ mutationFn: activateDIProposal, onSuccess: refresh, onError })
  const repoMut = useMutation({ mutationFn: () => setDIDevStudioRepo(repoDir), onSuccess: refresh, onError })

  const proposeMut = useMutation({
    onError,
    mutationFn: () => proposeDIImprovement({ description, agent }),
    onSuccess: () => {
      setDescription('')
      qc.invalidateQueries({ queryKey: ['di-devstudio'] })
      onNotice('Created isolated Git worktree proposal awaiting review and approval.')
    },
  })
  const approveMut = useMutation({
    onError,
    mutationFn: approveDIProposal,
    onSuccess: () => qc.invalidateQueries({ queryKey: ['di-devstudio'] }),
  })
  const rollbackMut = useMutation({
    onError,
    mutationFn: rollbackDIProposal,
    onSuccess: () => qc.invalidateQueries({ queryKey: ['di-devstudio'] }),
  })

  return (
    <div className="flex flex-col gap-5">
      {error && <p role="alert" className="text-sm text-danger">{String(error)}</p>}
      <section className="rounded-xl border border-border bg-panel p-4 text-[12px]">
        <p className="mb-2 break-all">Source checkout: {data?.repo_dir || 'Not configured'}</p>
        <div className="flex flex-wrap gap-2">
          <input aria-label="Source repository path" value={repoDir} onChange={(e) => setRepoDir(e.target.value)} placeholder="Absolute source checkout path" className="min-w-0 flex-1 rounded-lg border border-border bg-bg px-3 py-2" />
          <Button size="sm" disabled={!repoDir.trim() || repoMut.isPending} onClick={() => repoMut.mutate()}>Set source checkout</Button>
        </div>
      </section>
      <section className="rounded-xl border border-border bg-panel p-4">
        <div className="mb-3 flex items-center gap-2">
          <Sparkles size={16} className="text-primary" />
          <h2 className="text-[14px] font-semibold">Improve Design Insaeit Agent (Isolated Worktree)</h2>
        </div>
        <p className="mb-3 text-[12px] text-ink-2">
          Runs changes in an isolated Git worktree, verifies tests, preserves a rollback commit, and blocks autonomous edits to authentication, keychain, or security-policy files.
        </p>
        <div className="flex flex-col gap-2.5 sm:flex-row">
          <input
            type="text"
            aria-label="Improvement description"
            value={description}
            onChange={(e) => setDescription(e.target.value)}
            placeholder="Describe an improvement to Design Insaeit Agent…"
            className="flex-1 rounded-lg border border-border bg-bg px-3 py-2 text-[13px] text-ink"
          />
          <select
            aria-label="Execution agent"
            value={agent}
            onChange={(e) => setAgent(e.target.value)}
            className="rounded-lg border border-border bg-bg px-3 py-2 text-[13px] text-ink"
          >
            <option value="codex">Codex</option>
            <option value="claude">Claude Code</option>
            <option value="antigravity">Antigravity</option>
            <option value="opencode">OpenCode</option>
          </select>
          <Button
            variant="primary"
            disabled={!description.trim() || !data?.repo_dir || proposeMut.isPending}
            onClick={() => proposeMut.mutate()}
          >
            Create Isolated Proposal
          </Button>
        </div>

        {(data?.proposals ?? []).length > 0 && (
          <div className="mt-4 flex flex-col gap-2">
            {data?.proposals.map((prop) => (
              <div key={prop.id} className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-bg p-3 text-[12px]">
                <div>
                  <div className="font-medium">{prop.description}</div>
                  <div className="text-ink-2">
                    Status: <strong>{prop.status}</strong> • Agent: {prop.agent}
                    {prop.worktree_branch ? ` • Branch: ${prop.worktree_branch}` : ''}
                  </div>
                  {prop.failure_reason && <div role="alert" className="text-danger">{prop.failure_reason}</div>}
                  {prop.thread_id && <Link className="underline" to="/sessions/$sessionId" params={{ sessionId: prop.thread_id }}>Open execution thread</Link>}
                  {prop.blocked_reason && <div className="text-danger">{prop.blocked_reason}</div>}
                </div>
                <div className="flex gap-2">
                  {prop.status === 'awaiting_approval' && (
                    <Button size="sm" variant="primary" disabled={approveMut.isPending} onClick={() => approveMut.mutate(prop.id)}>
                      Approve & run
                    </Button>
                  )}
                  {['running', 'failed', 'ready_for_review'].includes(prop.status) && <Button size="sm" disabled={collectMut.isPending} onClick={() => collectMut.mutate(prop.id)}>Collect & verify</Button>}
                  {prop.status === 'ready_for_review' && <Button size="sm" variant="primary" disabled={!prop.tests_passed || activateMut.isPending} onClick={() => activateMut.mutate(prop.id)}>Activate reviewed build</Button>}
                  {prop.status === 'activated' && <Button size="sm" variant="ghost" disabled={rollbackMut.isPending} onClick={() => rollbackMut.mutate(prop.id)}>Rollback build</Button>}
                </div>
                <div className="w-full space-y-2">
                  {prop.test_output && <details><summary className="cursor-pointer">Tests: {prop.tests_passed ? 'passed' : 'not passed'}</summary><pre className="mt-2 max-h-72 overflow-auto whitespace-pre-wrap break-words rounded bg-panel p-3">{prop.test_output}</pre></details>}
                  {prop.diff_preview && <details><summary className="cursor-pointer">Review changes</summary><pre className="mt-2 max-h-96 overflow-auto rounded bg-panel p-3">{prop.diff_preview}</pre></details>}
                  {prop.build_log && <details><summary className="cursor-pointer">Build output</summary><pre className="mt-2 max-h-72 overflow-auto whitespace-pre-wrap break-words rounded bg-panel p-3">{prop.build_log}</pre></details>}
                </div>
              </div>
            ))}
          </div>
        )}
      </section>

      <section className="rounded-xl border border-border bg-panel p-4">
        <h2 className="text-[14px] font-semibold">Role presets ({data?.roles.length ?? 0})</h2>
        <p className="mb-3 text-[12px] text-ink-2">A reference list. Nothing in the app applies these presets yet.</p>
        <div className="grid gap-2.5 sm:grid-cols-2 lg:grid-cols-3">
          {(data?.roles ?? []).map((r) => (
            <div key={r.id} className="rounded-lg border border-border bg-bg p-3 text-[12px]">
              <div className="font-semibold">{r.name}</div>
              <p className="mt-1 text-ink-2">{r.instructions}</p>
              <div className="mt-2 text-[11px] text-ink-3">
                Primary: {r.preferred_model} • Fallback: {r.fallback_model} • Scope: {r.memory_scope}
              </div>
            </div>
          ))}
        </div>
      </section>

      <section className="rounded-xl border border-border bg-panel p-4">
        <div className="mb-3 flex items-center gap-2">
          <Shield size={15} />
          <h2 className="text-[14px] font-semibold">Developer Tooling & Integrations</h2>
        </div>
        <div className="grid gap-2 sm:grid-cols-2 md:grid-cols-3">
          {(data?.integrations ?? []).map((item) => (
            <div key={item.id} className="flex items-center justify-between rounded-lg border border-border bg-bg px-3 py-2 text-[12px]">
              <div>
                <div className="font-medium">{item.name}</div>
                <div className="max-w-[180px] truncate text-[11px] text-ink-3">{item.detail}</div>
              </div>
              {item.available ? (
                <CheckCircle2 size={15} className="shrink-0 text-emerald-500" />
              ) : (
                <span className="text-[11px] text-ink-3">Missing</span>
              )}
            </div>
          ))}
        </div>
      </section>
    </div>
  )
}
