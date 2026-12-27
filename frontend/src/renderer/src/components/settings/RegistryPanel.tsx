import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AlertTriangle } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { useToast } from '@/components/ui/toast'
import {
  exportDIRulesync,
  fetchDIRegistry,
  importDIRegistry,
  rollbackDIRegistry,
  toggleDIRegistryEntry,
} from '@/lib/api/dicoding'
import { useShowAdvancedPages } from './sections'

export function RegistryPanel() {
  const onNotice = useToast()
  const [advanced] = useShowAdvancedPages()
  const qc = useQueryClient()
  const { data, isPending, error } = useQuery({ queryKey: ['di-registry'], queryFn: fetchDIRegistry })
  const [search, setSearch] = useState('')
  const [kindFilter, setKindFilter] = useState('all')
  const [statusFilter, setStatusFilter] = useState<'all' | 'managed' | 'unimported' | 'requires_auth'>('all')

  const importMut = useMutation({
    onError: (err) => onNotice(String(err), 'danger'),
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
    onError: (err) => onNotice(String(err), 'danger'),
    mutationFn: (id: string) => rollbackDIRegistry(id),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['di-registry'] })
      onNotice('Rolled back canonical skill/MCP store.')
    },
  })
  const toggleMut = useMutation({
    onError: (err) => onNotice(String(err), 'danger'),
    mutationFn: ({ id, enabled }: { id: string; enabled: boolean }) => toggleDIRegistryEntry(id, enabled),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['di-registry'] }),
  })
  const exportMut = useMutation({
    onError: (err) => onNotice(String(err), 'danger'),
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
          {advanced && (
            <Button size="sm" variant="soft" disabled={exportMut.isPending} onClick={() => exportMut.mutate()}>
              Export Rulesync Formats
            </Button>
          )}
        </div>
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <input
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          aria-label="Filter registry"
          placeholder="Filter skills, plugins, MCPs by name or agent…"
          className="h-8 min-w-0 flex-[1_1_240px] rounded-lg border border-border bg-panel px-3 text-[12px] outline-none"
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

      {advanced && backups.length > 0 && (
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
