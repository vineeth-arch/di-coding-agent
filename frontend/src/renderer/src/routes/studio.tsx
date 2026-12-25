import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { createFileRoute, Link } from '@tanstack/react-router'
import {
  Activity,
  AlertTriangle,
  CheckCircle2,
  Compass,
  Cpu,
  FolderKanban,
  GitBranch,
  IndianRupee,
  Lock,
  OctagonX,
  Puzzle,
  RefreshCw,
  Shield,
  Sparkles,
  Wrench,
} from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { RecoveryPanel } from '@/components/studio/RecoveryPanel'
import { PrivacyPanel } from '@/components/studio/PrivacyPanel'
import { SpendPanel } from '@/components/studio/SpendPanel'
import { DiscoverPanel } from '@/components/studio/DiscoverPanel'
import { ProjectPanel } from '@/components/studio/ProjectPanel'
import { GitHubPanel } from '@/components/studio/GitHubPanel'
import {
  approveDIProposal,
  collectDIProposal,
  activateDIProposal,
  setDIDevStudioRepo,
  exportDIRulesync,
  fetchDIDevStudio,
  fetchDIFailoverPolicy,
  fetchDIProviders,
  fetchDIQuota,
  fetchDIRegistry,
  importDIRegistry,
  proposeDIImprovement,
  rollbackDIProposal,
  rollbackDIRegistry,
  saveDIFailoverPolicy,
  setDIProviderPolicy,
  stopAllDIAgents,
  testDIProvider,
  toggleDIRegistryEntry,
  type FailoverPolicy,
  type ProviderView,
} from '@/lib/api/dicoding'

export const Route = createFileRoute('/studio')({
  component: StudioPage,
})

type StudioTab = 'providers' | 'quota' | 'registry' | 'devstudio' | 'recovery' | 'privacy' | 'spend' | 'discover' | 'project' | 'github'

const ROUTING_MODES = [
  { id: 'manual', label: 'Manual Selection' },
  { id: 'suggest_fallback', label: 'Suggest Fallback' },
  { id: 'auto_safe_fallback', label: 'Automatic Safe Fallback' },
  { id: 'preferred_order', label: 'Preferred Provider Order' },
  { id: 'highest_quota', label: 'Highest Remaining Quota' },
  { id: 'local_only', label: 'Local-Only Mode' },
  { id: 'subscription_only', label: 'Subscription-Only Mode' },
  { id: 'task_based', label: 'Task-Based Routing' },
] as const

function StudioPage() {
  const [tab, setTab] = useState<StudioTab>('providers')
  const [statusBanner, setStatusBanner] = useState<string | null>(null)
  const qc = useQueryClient()

  const stopAllMut = useMutation({
    mutationFn: stopAllDIAgents,
    onSuccess: (res) => {
      setStatusBanner(`Stopped ${res.stopped} active agent session(s).`)
      qc.invalidateQueries({ queryKey: ['di-devstudio'] })
    },
    onError: (err) => setStatusBanner(String(err)),
  })

  return (
    <div className="flex h-full flex-col overflow-hidden bg-bg text-ink">
      <header className="flex flex-wrap items-center justify-between gap-3 border-b border-border px-5 py-3.5">
        <div>
          <h1 className="text-[16px] font-semibold tracking-tight">Design Insaeit Agent Studio</h1>
          <p className="text-[12px] text-ink-2">
            Unified providers, live quotas, safe cross-agent failover, skills & self-improvement
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant="danger"
            size="sm"
            onClick={() => stopAllMut.mutate()}
            disabled={stopAllMut.isPending}
          >
            <OctagonX size={14} />
            Stop All Agents
          </Button>
        </div>
      </header>

      <nav
        aria-label="Studio sections"
        className="flex gap-1 overflow-x-auto border-b border-border bg-panel/40 px-5 py-2"
      >
        {(
          [
            { id: 'providers', label: 'Providers & Models', Icon: Cpu },
            { id: 'quota', label: 'Quota & Failover', Icon: Activity },
            { id: 'registry', label: 'Skills & MCP Registry', Icon: Puzzle },
            { id: 'devstudio', label: 'Developer Studio', Icon: Wrench },
            { id: 'recovery', label: 'Recovery & History', Icon: RefreshCw },
            { id: 'privacy', label: 'Privacy', Icon: Lock },
            { id: 'spend', label: 'Spend', Icon: IndianRupee },
            { id: 'discover', label: 'Discover MCP', Icon: Compass },
            { id: 'project', label: 'Project Tools', Icon: FolderKanban },
            { id: 'github', label: 'GitHub', Icon: GitBranch },
          ] as const
        ).map(({ id, label, Icon }) => (
          <Button
            key={id}
            size="sm"
            variant="secondary"
            active={tab === id}
            onClick={() => setTab(id)}
          >
            <Icon size={14} />
            {label}
          </Button>
        ))}
      </nav>

      {statusBanner && (
        <div className="flex items-center justify-between border-b border-border bg-surface-2 px-5 py-2 text-[12px] text-ink">
          <span>{statusBanner}</span>
          <button
            type="button"
            onClick={() => setStatusBanner(null)}
            className="text-ink-2 hover:text-ink"
          >
            Dismiss
          </button>
        </div>
      )}

      <div className="min-h-0 flex-1 overflow-y-auto p-5">
        <div className="mx-auto flex max-w-[1040px] flex-col gap-5">
          {tab === 'providers' && <ProvidersPanel onNotice={setStatusBanner} />}
          {tab === 'quota' && <QuotaAndFailoverPanel onNotice={setStatusBanner} />}
          {tab === 'registry' && <RegistryPanel onNotice={setStatusBanner} />}
          {tab === 'devstudio' && <DevStudioPanel onNotice={setStatusBanner} />}
          {tab === 'recovery' && <RecoveryPanel onNotice={setStatusBanner} />}
          {tab === 'privacy' && <PrivacyPanel />}
          {tab === 'spend' && <SpendPanel />}
          {tab === 'discover' && <DiscoverPanel />}
          {tab === 'project' && <ProjectPanel />}
          {tab === 'github' && <GitHubPanel />}
        </div>
      </div>
    </div>
  )
}

function ProvidersPanel({ onNotice }: { onNotice: (msg: string) => void }) {
  const qc = useQueryClient()
  const { data, isPending } = useQuery({ queryKey: ['di-providers'], queryFn: fetchDIProviders })
  const testMut = useMutation({
    mutationFn: testDIProvider,
    onSuccess: (res) => onNotice(`${res.id}: ${res.message} (${res.latency_ms} ms)`),
    onError: (err) => onNotice(`Connection test error: ${String(err)}`),
  })
  const policyMut = useMutation({
    mutationFn: ({ p, paidApiEnabled }: { p: ProviderView; paidApiEnabled: boolean }) =>
      setDIProviderPolicy(p.id, {
        enabled: p.enabled,
        paid_api_enabled: paidApiEnabled,
        preferred_order: p.preferred_order,
      }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['di-providers'] }),
  })

  if (isPending) return <p className="text-sm text-ink-2">Loading providers…</p>
  const providers = data?.providers ?? []

  return (
    <div className="grid gap-3 md:grid-cols-2">
      {providers.map((p) => (
        <div key={p.id} className="flex flex-col gap-2.5 rounded-xl border border-border bg-panel p-4">
          <div className="flex items-start justify-between gap-2">
            <div>
              <div className="flex items-center gap-2">
                <h2 className="text-[14px] font-semibold">{p.label}</h2>
                <span className="rounded-full bg-surface-2 px-2 py-0.5 text-[11px] text-ink-2">
                  {p.mode}
                </span>
              </div>
              <p className="mt-0.5 text-[12px] text-ink-2">
                Health: <strong className="text-ink">{p.health}</strong>
                {p.auth_method ? ` • Auth: ${p.auth_method}` : ''}
                {p.account_identity ? ` • ${p.account_identity}` : ''}
              </p>
            </div>
            <Button size="sm" variant="soft" onClick={() => testMut.mutate(p.id)}>
              Test
            </Button>
          </div>

          {p.error && <p className="text-[12px] text-danger">{p.error}</p>}
          {p.concurrency_warning && (
            <p className="rounded-lg bg-surface-2 px-2.5 py-1.5 text-[11px] text-ink-2">
              {p.concurrency_warning}
            </p>
          )}

          {p.paid_api && (
            <label className="flex items-center justify-between rounded-lg border border-border px-3 py-2 text-[12px]">
              <span>Paid API billing (opt-in only, disabled by default)</span>
              <input
                type="checkbox"
                checked={p.paid_api_enabled}
                onChange={(e) => policyMut.mutate({ p, paidApiEnabled: e.target.checked })}
              />
            </label>
          )}

          <div className="text-[12px] text-ink-2">
            {p.models.length > 0 ? (
              <div className="flex flex-wrap gap-1.5">
                {p.models.slice(0, 6).map((m) => (
                  <span
                    key={m.id}
                    className="rounded-md bg-surface-2 px-2 py-0.5 text-[11px] text-ink"
                    title={m.recommended_role || m.tool_support_source || ''}
                  >
                    {m.label}
                    {m.estimated_ram_gb ? ` (~${m.estimated_ram_gb}GB)` : ''}
                  </span>
                ))}
                {p.models.length > 6 && (
                  <span className="text-[11px] text-ink-3">+{p.models.length - 6} more</span>
                )}
              </div>
            ) : (
              <span>No live models discovered yet.</span>
            )}
          </div>
        </div>
      ))}
    </div>
  )
}

function QuotaAndFailoverPanel({ onNotice }: { onNotice: (msg: string) => void }) {
  const qc = useQueryClient()
  const [forceRefresh, setForceRefresh] = useState(false)
  const quotaQ = useQuery({
    queryKey: ['di-quota', forceRefresh],
    queryFn: () => fetchDIQuota(forceRefresh),
  })
  const policyQ = useQuery({ queryKey: ['di-failover-policy'], queryFn: fetchDIFailoverPolicy })

  const savePolicyMut = useMutation({
    mutationFn: (next: FailoverPolicy) => saveDIFailoverPolicy(next),
    onSuccess: (saved) => {
      qc.setQueryData(['di-failover-policy'], saved)
      onNotice(`Routing updated to "${saved.mode}".`)
    },
  })

  const snap = quotaQ.data
  const policy = policyQ.data

  return (
    <div className="flex flex-col gap-5">
      <section className="rounded-xl border border-border bg-panel p-4">
        <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-[14px] font-semibold">Live Subscription Quotas (CodexBar)</h2>
            <p className="text-[12px] text-ink-2">
              {snap?.codexbar_available
                ? `Connected to ${snap.codexbar_version || 'CodexBar CLI'}`
                : 'CodexBar unavailable — reporting Unknown without fabricating figures'}
            </p>
          </div>
          <Button
            size="sm"
            variant="soft"
            onClick={() => {
              setForceRefresh(true)
              qc.invalidateQueries({ queryKey: ['di-quota'] })
            }}
          >
            <RefreshCw size={13} />
            Refresh Quotas
          </Button>
        </div>

        <div className="grid gap-3 md:grid-cols-2">
          {(snap?.providers ?? []).map((q) => (
            <div key={q.provider} className="rounded-lg border border-border bg-bg p-3 text-[12px]">
              <div className="flex items-center justify-between">
                <span className="font-semibold capitalize">{q.provider}</span>
                <span className="rounded-full bg-surface-2 px-2 py-0.5 text-[11px] text-ink-2">
                  {q.availability} • {q.provenance}
                </span>
              </div>
              {q.account_identity && (
                <p className="mt-1 text-ink-2">
                  {q.account_identity} {q.plan ? `(${q.plan})` : ''}
                </p>
              )}
              <div className="mt-2 grid grid-cols-2 gap-2">
                <div className="rounded-md bg-panel p-2">
                  <div className="text-[11px] text-ink-3">Session</div>
                  <div className="text-[13px] font-medium">
                    {q.session?.remaining_percent !== undefined
                      ? `${q.session.remaining_percent.toFixed(0)}% left`
                      : 'Unknown'}
                  </div>
                  {q.session?.reset_countdown && (
                    <div className="text-[11px] text-ink-2">Resets in {q.session.reset_countdown}</div>
                  )}
                </div>
                <div className="rounded-md bg-panel p-2">
                  <div className="text-[11px] text-ink-3">Weekly</div>
                  <div className="text-[13px] font-medium">
                    {q.weekly?.remaining_percent !== undefined
                      ? `${q.weekly.remaining_percent.toFixed(0)}% left`
                      : 'Unknown'}
                  </div>
                  {q.weekly?.reset_countdown && (
                    <div className="text-[11px] text-ink-2">Resets in {q.weekly.reset_countdown}</div>
                  )}
                </div>
              </div>
              {q.forecast?.summary && (
                <p className="mt-2 text-[11px] text-ink-2">{q.forecast.summary}</p>
              )}
              {q.local_tokens && (
                <p className="mt-1 text-[11px] text-ink-3">
                  Local counted (7d): {q.local_tokens.input_tokens} in / {q.local_tokens.output_tokens} out
                </p>
              )}
            </div>
          ))}
        </div>
      </section>

      {policy && (
        <section className="rounded-xl border border-border bg-panel p-4">
          <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
            <div>
              <h2 className="text-[14px] font-semibold">Automatic Failover & Continuity Routing</h2>
              <p className="text-[12px] text-ink-2">
                Defaults to subscription-backed agents with paid APIs disabled.
              </p>
            </div>
            <Button
              size="sm"
              variant={policy.stopped ? 'primary' : 'danger'}
              onClick={() => savePolicyMut.mutate({ ...policy, stopped: !policy.stopped })}
            >
              {policy.stopped ? 'Resume Auto Routing' : 'Pause Auto Routing'}
            </Button>
          </div>
          <div className="grid gap-3 md:grid-cols-2">
            <label className="flex flex-col gap-1 text-[12px]">
              <span className="text-ink-2">Routing Mode</span>
              <select
                value={policy.mode}
                onChange={(e) => savePolicyMut.mutate({ ...policy, mode: e.target.value })}
                className="rounded-lg border border-border bg-bg px-3 py-2 text-[13px] text-ink"
              >
                {ROUTING_MODES.map((m) => (
                  <option key={m.id} value={m.id}>
                    {m.label}
                  </option>
                ))}
              </select>
            </label>
            <label className="flex items-center justify-between rounded-lg border border-border bg-bg px-3 py-2 text-[12px]">
              <span>Subscription-only routing</span>
              <input
                type="checkbox"
                checked={policy.subscription_only}
                onChange={(e) => savePolicyMut.mutate({ ...policy, subscription_only: e.target.checked })}
              />
            </label>
            <label className="flex items-center justify-between gap-3 rounded-lg border border-border bg-bg px-3 py-2 text-[12px]">
              <span className="flex flex-col">
                <span>Switch before a limit runs out</span>
                <span className="text-[11px] text-ink-3">After a turn ends at the handoff level, move the thread to the next provider.</span>
              </span>
              <input
                type="checkbox"
                checked={Boolean(policy.proactive_handoff)}
                onChange={(e) => savePolicyMut.mutate({ ...policy, proactive_handoff: e.target.checked })}
              />
            </label>
          </div>
        </section>
      )}
    </div>
  )
}

function RegistryPanel({ onNotice }: { onNotice: (msg: string) => void }) {
  const qc = useQueryClient()
  const { data, isPending, error } = useQuery({ queryKey: ['di-registry'], queryFn: fetchDIRegistry })
  const [search, setSearch] = useState('')
  const [kindFilter, setKindFilter] = useState('all')
  const [statusFilter, setStatusFilter] = useState<'all' | 'managed' | 'unimported' | 'requires_auth'>('all')

  const importMut = useMutation({
    onError: (err) => onNotice(String(err)),
    mutationFn: (ids: string[]) => importDIRegistry(ids),
    onSuccess: (res) => {
      qc.invalidateQueries({ queryKey: ['di-registry'] })
      const importedCount = res.imported?.length ?? 0
      const skippedCount = res.skipped?.length ?? 0
      const errCount = res.errors?.length ?? 0
      const parts = [`Consolidated ${importedCount} entr${importedCount === 1 ? 'y' : 'ies'}`]
      if (skippedCount > 0) parts.push(`${skippedCount} duplicate(s) skipped`)
      if (errCount > 0) {
        const firstErr = res.errors?.[0]
        parts.push(`${errCount} need attention (${firstErr?.name || firstErr?.entry_id}: ${firstErr?.error})`)
      }
      onNotice(`${parts.join(' • ')}.`)
    },
  })
  const rollbackMut = useMutation({
    onError: (err) => onNotice(String(err)),
    mutationFn: (id: string) => rollbackDIRegistry(id),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['di-registry'] })
      onNotice('Rolled back canonical skill/MCP store.')
    },
  })
  const toggleMut = useMutation({
    onError: (err) => onNotice(String(err)),
    mutationFn: ({ id, enabled }: { id: string; enabled: boolean }) => toggleDIRegistryEntry(id, enabled),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['di-registry'] }),
  })
  const exportMut = useMutation({
    onError: (err) => onNotice(String(err)),
    mutationFn: () => exportDIRulesync(['claude', 'codex', 'antigravity', 'opencode']),
    onSuccess: (res) => onNotice(`Exported Rulesync bundle to ${res.target_dir} (${res.files.length} paths).`),
  })

  if (isPending) return <p className="text-sm text-ink-2">Scanning agent plugins, skills, and MCP configs…</p>
  if (error) return <p role="alert" className="text-sm text-danger">{String(error)}</p>
  const entries = data?.entries ?? []
  const backups = data?.backups ?? []
  const importable = entries.filter((e) => !e.imported && ['skill', 'mcp_server'].includes(e.kind)).map((e) => e.id)
  const q = search.trim().toLowerCase()
  const filtered = entries.filter((e) => {
    if (kindFilter !== 'all' && e.kind !== kindFilter) return false
    if (statusFilter === 'managed' && !e.managed) return false
    if (statusFilter === 'unimported' && (e.imported || !['skill', 'mcp_server'].includes(e.kind))) return false
    if (statusFilter === 'requires_auth' && e.application_status !== 'requires_auth' && e.compatibility !== 'requires_auth') return false
    if (!q) return true
    const srcs = (e.sources && e.sources.length > 0 ? e.sources : [e.source_agent]).join(' ').toLowerCase()
    return (
      e.name.toLowerCase().includes(q) ||
      srcs.includes(q) ||
      (e.description ?? '').toLowerCase().includes(q)
    )
  })

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-border bg-panel p-4">
        <div>
          <h2 className="text-[14px] font-semibold">Central Skill, Plugin & MCP Registry</h2>
          <p className="text-[12px] text-ink-2">
            Consolidated {entries.length} unique entries across Design Insaeit, Claude, Codex, Antigravity, OpenCode & shared skills (secrets excluded).
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          {importable.length > 0 && (
            <Button size="sm" variant="primary" disabled={importMut.isPending} onClick={() => importMut.mutate(importable)}>
              {importMut.isPending ? 'Consolidating…' : `Consolidate & Import All (${importable.length})`}
            </Button>
          )}
          <Button size="sm" variant="soft" disabled={exportMut.isPending} onClick={() => exportMut.mutate()}>
            Export Rulesync Formats
          </Button>
        </div>
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <input
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          aria-label="Filter registry"
          placeholder="Filter skills, plugins, MCPs by name or agent…"
          className="h-8 min-w-[240px] flex-1 rounded-lg border border-border bg-panel px-3 text-[12px] outline-none"
        />
        {['all', 'skill', 'plugin', 'command', 'subagent', 'mcp_server'].map((k) => (
          <Button
            key={k}
            size="sm"
            variant={kindFilter === k ? 'primary' : 'soft'}
            onClick={() => setKindFilter(k)}
          >
            {k === 'all' ? `All (${entries.length})` : k}
          </Button>
        ))}
      </div>

      <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
        {(
          [
            { id: 'all', label: 'All statuses' },
            { id: 'managed', label: 'Managed' },
            { id: 'unimported', label: 'Needs Import' },
            { id: 'requires_auth', label: 'Requires Auth' },
          ] as const
        ).map((s) => (
          <Button
            key={s.id}
            size="sm"
            variant={statusFilter === s.id ? 'secondary' : 'ghost'}
            onClick={() => setStatusFilter(s.id)}
          >
            {s.label}
          </Button>
        ))}
        <span className="ml-auto text-ink-3">Showing {filtered.length} of {entries.length}</span>
      </div>

      {backups.length > 0 && (
        <div className="flex flex-wrap items-center gap-2 rounded-xl border border-border bg-panel px-4 py-2.5 text-[12px]">
          <span className="text-ink-2">Latest backup:</span>
          <span>{backups[backups.length - 1]?.id}</span>
          <Button
            size="sm"
            variant="ghost"
            disabled={rollbackMut.isPending}
            onClick={() => rollbackMut.mutate(backups[backups.length - 1].id)}
          >
            Rollback
          </Button>
        </div>
      )}

      <div className="grid gap-2.5">
        {filtered.map((entry) => {
          const sources = entry.sources && entry.sources.length > 0 ? entry.sources : [entry.source_agent]
          const canToggle = Boolean(entry.managed) && ['skill', 'mcp_server'].includes(entry.kind)
          return (
            <div
              key={entry.id}
              className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-border bg-panel px-4 py-3 text-[12px]"
            >
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className="font-semibold text-[13px]">{entry.name}</span>
                  <span className="rounded-full bg-surface-2 px-2 py-0.5 text-[11px]">{entry.kind}</span>
                  {sources.map((src) => (
                    <span key={src} className="rounded-full bg-surface-2 px-2 py-0.5 text-[11px] text-ink-2">
                      {src}
                    </span>
                  ))}
                  {entry.transport && (
                    <span className="rounded-full bg-surface-2 px-2 py-0.5 text-[11px] text-ink-3">
                      {entry.transport}
                    </span>
                  )}
                  <span className="rounded-full bg-surface-2 px-2 py-0.5 text-[11px]">
                    {entry.application_status || entry.compatibility}
                  </span>
                  {entry.conflicts && entry.conflicts.length > 0 && (
                    <span className="inline-flex items-center gap-1 text-[11px] text-amber-500">
                      <AlertTriangle size={12} /> Conflict: {entry.conflicts.join(', ')}
                    </span>
                  )}
                </div>
                {entry.description && <p className="mt-1 truncate text-ink-2">{entry.description}</p>}
              </div>
              <div className="flex items-center gap-2">
                {!entry.imported && ['skill', 'mcp_server'].includes(entry.kind) && (
                  <Button size="sm" variant="soft" disabled={importMut.isPending} onClick={() => importMut.mutate([entry.id])}>
                    Import
                  </Button>
                )}
                <Button
                  size="sm"
                  variant={canToggle && entry.enabled ? 'soft' : 'ghost'}
                  disabled={!canToggle || toggleMut.isPending}
                  title={canToggle ? 'Toggle availability across all agents' : 'Import before managing runtime availability'}
                  onClick={() => toggleMut.mutate({ id: entry.id, enabled: !entry.enabled })}
                >
                  {!entry.managed ? 'External' : entry.enabled ? 'Enabled' : 'Disabled'}
                </Button>
              </div>
            </div>
          )
        })}
      </div>
    </div>
  )
}

function DevStudioPanel({ onNotice }: { onNotice: (msg: string) => void }) {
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
        <h2 className="mb-3 text-[14px] font-semibold">Multi-Agent Role Presets ({data?.roles.length ?? 0})</h2>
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
