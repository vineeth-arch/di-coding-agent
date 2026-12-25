import { useMutation, useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { mcpServersQuery } from '@/lib/api/mcp'
import { projectsQuery } from '@/lib/api/projects'
import {
  checkMCPHealth,
  fetchMCPRecommendations,
  searchRemoteMCP,
} from '@/lib/api/dicoding'
import { friendlyError, healthSummary, validProjectId } from './panelUtils'

const INPUT = 'rounded-lg border border-border bg-bg px-3 py-2 text-[13px] text-ink focus-visible:outline focus-visible:outline-2 focus-visible:outline-primary'

export function DiscoverPanel() {
  const [query, setQuery] = useState('')
  const [submitted, setSubmitted] = useState('')
  const [projectId, setProjectId] = useState('')
  const projects = useQuery(projectsQuery)
  const results = useQuery({
    queryKey: ['di-mcp-search', submitted],
    queryFn: () => searchRemoteMCP(submitted),
    enabled: submitted !== '',
  })
  const recs = useQuery({
    queryKey: ['di-mcp-recs', projectId],
    queryFn: () => fetchMCPRecommendations(projectId),
    enabled: projectId !== '',
  })

  useEffect(() => {
    const valid = validProjectId(projectId, projects.data)
    if (valid !== projectId) setProjectId(valid)
  }, [projectId, projects.data])
  const recList = recs.data?.recommendations ?? []
  const status = results.isFetching
    ? 'Searching…'
    : results.data && (results.data.servers ?? []).length === 0
      ? 'No servers found.'
      : recs.isFetching
        ? 'Loading recommendations…'
        : recs.data && recList.length === 0
          ? 'No recommendations for this project.'
          : ''

  return (
    <section className="space-y-5" aria-labelledby="discover-heading">
      <p role="status" aria-live="polite" className="text-sm text-ink-2 empty:hidden">{status}</p>
      <h2 id="discover-heading" className="text-sm font-semibold">Discover MCP servers</h2>
      <form
        className="flex flex-wrap items-end gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          setSubmitted(query.trim())
        }}
      >
        <label className="flex flex-col gap-1 text-[12px]">
          Search the official MCP registry
          <input className={`${INPUT} w-72`} value={query} onChange={(e) => setQuery(e.target.value)} />
        </label>
        <Button type="submit" size="sm" variant="soft" disabled={query.trim() === ''}>Search</Button>
      </form>
      {results.error && <p role="alert" className="text-sm text-danger">{friendlyError(results.error)}</p>}
      <ul className="space-y-2">
        {(results.data?.servers ?? []).map((s) => (
          <li key={`${s.name}@${s.version}`} className="rounded-xl border border-border bg-panel p-3 text-[12px]">
            <span className="text-[13px] font-medium">{s.name}</span> <span className="text-ink-2">v{s.version}</span>
            <span className="ml-2 rounded-full bg-surface-2 px-2 py-0.5 text-ink-2">
              {[s.is_remote && 'remote', s.is_local && 'local'].filter(Boolean).join(' + ') || 'unknown'}
            </span>
            {s.description && <p className="mt-1 text-ink-2">{s.description}</p>}
          </li>
        ))}
      </ul>

      <div className="space-y-2">
        <h3 className="text-[13px] font-semibold">Recommended for a project</h3>
        <label className="flex flex-col gap-1 text-[12px]">
          Project
          <select className={`${INPUT} w-72`} value={projectId} onChange={(e) => setProjectId(e.target.value)}>
            <option value="">Select a project…</option>
            {(projects.data ?? []).map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
          </select>
        </label>
        {projects.error && <p role="alert" className="text-sm text-danger">{friendlyError(projects.error)}</p>}
        {recs.error && <p role="alert" className="text-sm text-danger">{friendlyError(recs.error)}</p>}
        <ul className="space-y-2">
          {(recs.data?.recommendations ?? []).map((r) => (
            <li key={r.id} className="rounded-xl border border-border bg-panel p-3 text-[12px]">
              <span className="text-[13px] font-medium">{r.name}</span>
              <span className="ml-2 text-ink-2">{r.category} · {r.transport}{r.already_installed ? ' · installed' : ''}</span>
              <p className="mt-1">{r.reason}</p>
              {r.overlaps_with && <p className="text-ink-2">Overlaps with {r.overlaps_with}.</p>}
              {(r.evidence ?? []).length > 0 && (
                <ul className="mt-1 list-disc pl-4 text-ink-2">
                  {r.evidence.slice(0, 4).map((ev) => <li key={ev}>{ev}</li>)}
                </ul>
              )}
              <p className="text-ink-2">Permissions: {r.permissions}</p>
            </li>
          ))}
        </ul>
      </div>

      <InstalledHealth />
    </section>
  )
}

function InstalledHealth() {
  const registry = useQuery(mcpServersQuery)
  const servers = registry.data?.servers ?? []

  return (
    <div className="space-y-2">
      <h3 className="text-[13px] font-semibold">Installed MCP servers</h3>
      {registry.isPending && <p className="text-sm text-ink-2">Loading installed servers…</p>}
      {registry.error && <p role="alert" className="text-sm text-danger">{friendlyError(registry.error)}</p>}
      {registry.data && servers.length === 0 && <p className="text-sm text-ink-2">No MCP servers installed.</p>}
      <ul className="space-y-2">
        {servers.map((s) => <HealthRow key={s.id} id={s.id} name={s.name} />)}
      </ul>
    </div>
  )
}

function HealthRow({ id, name }: { id: string; name: string }) {
  const check = useMutation({ mutationFn: () => checkMCPHealth(id) })
  return (
    <li className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-border bg-panel p-3 text-[12px]">
      <span>
        {name}
        <span role="status" className="ml-2 text-ink-2">
          {check.isPending ? 'Checking…' : check.data ? healthSummary(check.data) : check.error ? `error: ${friendlyError(check.error)}` : ''}
        </span>
      </span>
      <Button size="sm" variant="soft" disabled={check.isPending} onClick={() => check.mutate()}>
        Check health<span className="sr-only">: {name}</span>
      </Button>
    </li>
  )
}
