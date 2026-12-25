import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { projectsQuery } from '@/lib/api/projects'
import {
  approveProjectDecision,
  fetchDesignTokens,
  fetchProjectDecisions,
  fetchQASuites,
  runQA,
  updateDesignToken,
  type DesignToken,
} from '@/lib/api/dicoding'
import { errorMessage, isConflict, suiteCounts } from './panelUtils'

const INPUT = 'rounded-lg border border-border bg-bg px-3 py-2 text-[13px] text-ink focus-visible:outline focus-visible:outline-2 focus-visible:outline-primary'

export function ProjectPanel() {
  const projects = useQuery(projectsQuery)
  const [projectId, setProjectId] = useState('')
  return (
    <section className="space-y-5" aria-labelledby="project-heading">
      <h2 id="project-heading" className="text-sm font-semibold">Project tools</h2>
      <label className="flex flex-col gap-1 text-[12px]">
        Project
        <select className={`${INPUT} w-72`} value={projectId} onChange={(e) => setProjectId(e.target.value)}>
          <option value="">Select a project…</option>
          {(projects.data ?? []).map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
        </select>
      </label>
      {projects.isPending && <p className="text-sm text-ink-2">Loading projects…</p>}
      {projects.error && <p role="alert" className="text-sm text-danger">{errorMessage(projects.error)}</p>}
      {projects.data?.length === 0 && <p className="text-sm text-ink-2">No projects yet.</p>}
      {projectId && (
        <>
          <Decisions key={`d-${projectId}`} projectId={projectId} />
          <QA key={`q-${projectId}`} projectId={projectId} />
          <Tokens key={`t-${projectId}`} projectId={projectId} />
        </>
      )}
    </section>
  )
}

function Decisions({ projectId }: { projectId: string }) {
  const qc = useQueryClient()
  const key = ['di-decisions', projectId]
  const list = useQuery({ queryKey: key, queryFn: () => fetchProjectDecisions(projectId) })
  const approve = useMutation({
    mutationFn: (id: string) => approveProjectDecision(projectId, id),
    onSettled: () => qc.invalidateQueries({ queryKey: key }),
  })
  const items = list.data?.decisions ?? []
  return (
    <div className="space-y-2">
      <h3 className="text-[13px] font-semibold">Decisions</h3>
      {list.isPending && <p className="text-sm text-ink-2">Loading decisions…</p>}
      {list.error && <p role="alert" className="text-sm text-danger">{errorMessage(list.error)}</p>}
      {list.data && items.length === 0 && <p className="text-sm text-ink-2">No decisions recorded.</p>}
      {approve.error && <p role="alert" className="text-sm text-danger">{errorMessage(approve.error)}</p>}
      <ul className="space-y-2">
        {items.map((d) => (
          <li key={d.id} className="flex flex-wrap items-start justify-between gap-2 rounded-xl border border-border bg-panel p-3 text-[12px]">
            <div className="min-w-0">
              <span className="text-[13px] font-medium">{d.title}</span>
              <span className="ml-2 rounded-full bg-surface-2 px-2 py-0.5 text-ink-2">{d.status}</span>
              <p className="mt-1 text-ink-2">{d.rationale}</p>
            </div>
            {d.status === 'proposed' && (
              <Button size="sm" variant="soft" disabled={approve.isPending} onClick={() => approve.mutate(d.id)}>
                Approve<span className="sr-only">: {d.title}</span>
              </Button>
            )}
          </li>
        ))}
      </ul>
    </div>
  )
}

function QA({ projectId }: { projectId: string }) {
  const suites = useQuery({ queryKey: ['di-qa-suites', projectId], queryFn: () => fetchQASuites(projectId) })
  const run = useMutation({ mutationFn: () => runQA(projectId) })
  const list = suites.data?.suites ?? []
  const runError = run.error
    ? isConflict(run.error) ? 'A QA run is already in progress for this project.' : errorMessage(run.error)
    : null
  return (
    <div className="space-y-2">
      <div className="flex items-center justify-between">
        <h3 className="text-[13px] font-semibold">QA</h3>
        <Button size="sm" variant="soft" disabled={run.isPending || list.length === 0} onClick={() => run.mutate()}>
          {run.isPending ? 'Running…' : 'Run QA'}
        </Button>
      </div>
      {suites.isPending && <p className="text-sm text-ink-2">Detecting suites…</p>}
      {suites.error && <p role="alert" className="text-sm text-danger">{errorMessage(suites.error)}</p>}
      {suites.data && list.length === 0 && <p className="text-sm text-ink-2">No test suites detected.</p>}
      <ul className="space-y-1 text-[12px]">
        {list.map((s) => {
          const r = run.data?.result.suites.find((x) => x.kind === s.kind)
          return (
            <li key={s.kind} className="rounded-lg border border-border bg-panel px-3 py-2">
              <span className="font-medium">{s.kind}</span> · {r ? r.status : s.status}
              {r && <span className="text-ink-2"> · {suiteCounts(r)}</span>}
              {(r?.error || s.reason) && <span className="block text-ink-2">{r?.error || s.reason}</span>}
            </li>
          )
        })}
      </ul>
      {runError && <p role="alert" className="text-[12px] text-danger">{runError}</p>}
      {run.data && (
        <pre tabIndex={0} aria-label="QA evidence" className="max-h-80 overflow-auto whitespace-pre-wrap rounded-xl border border-border bg-panel p-3 text-[11px] focus-visible:outline focus-visible:outline-2 focus-visible:outline-primary">
          {run.data.markdown}
        </pre>
      )}
    </div>
  )
}

function Tokens({ projectId }: { projectId: string }) {
  const qc = useQueryClient()
  const key = ['di-tokens', projectId]
  const tokens = useQuery({ queryKey: key, queryFn: () => fetchDesignTokens(projectId) })
  const [editing, setEditing] = useState<DesignToken | null>(null)
  const [value, setValue] = useState('')
  const [diff, setDiff] = useState<string | null>(null)
  const [notice, setNotice] = useState<string | null>(null)
  const save = useMutation({
    mutationFn: (t: DesignToken) =>
      updateDesignToken(projectId, {
        file: t.file, name: t.name, selector: t.selector, line: t.line, oldValue: t.value, newValue: value,
      }),
    onSuccess: (res) => {
      setDiff(res.diff)
      setNotice(null)
      setEditing(null)
      qc.invalidateQueries({ queryKey: key })
    },
    onError: (err) => {
      if (isConflict(err)) {
        setEditing(null)
        setDiff(null)
        setNotice('That value changed on disk since it was loaded. The table has been reloaded; try again.')
        qc.invalidateQueries({ queryKey: key })
      }
    },
  })
  const list = tokens.data?.tokens ?? []
  return (
    <div className="space-y-2">
      <h3 className="text-[13px] font-semibold">Design tokens</h3>
      {tokens.isPending && <p className="text-sm text-ink-2">Loading tokens…</p>}
      {tokens.error && <p role="alert" className="text-sm text-danger">{errorMessage(tokens.error)}</p>}
      {tokens.data && list.length === 0 && <p className="text-sm text-ink-2">No CSS custom properties found.</p>}
      {tokens.data?.truncated && <p className="text-[12px] text-ink-2">Showing a truncated list.</p>}
      {notice && <p role="status" className="text-[12px] text-ink">{notice}</p>}
      {save.error && !isConflict(save.error) && <p role="alert" className="text-[12px] text-danger">{errorMessage(save.error)}</p>}
      {list.length > 0 && (
        <table className="w-full text-left text-[12px]">
          <caption className="sr-only">Design tokens</caption>
          <thead className="text-ink-2"><tr><th scope="col">Token</th><th scope="col">Value</th><th scope="col">Source</th><th scope="col"><span className="sr-only">Actions</span></th></tr></thead>
          <tbody>
            {list.map((t) => {
              const id = `${t.file}:${t.line}:${t.name}`
              const isEditing = editing && `${editing.file}:${editing.line}:${editing.name}` === id
              return (
                <tr key={id} className="border-t border-border">
                  <td className="py-1.5 pr-2 font-mono">{t.name}</td>
                  <td className="pr-2">
                    {isEditing ? (
                      <form className="flex gap-1" onSubmit={(e) => { e.preventDefault(); save.mutate(t) }}>
                        <input className={`${INPUT} py-1`} aria-label={`New value for ${t.name}`} value={value} onChange={(e) => setValue(e.target.value)} autoFocus />
                        <Button type="submit" size="sm" variant="soft" disabled={save.isPending || value === t.value}>Save</Button>
                        <Button type="button" size="sm" variant="ghost" onClick={() => setEditing(null)}>Cancel</Button>
                      </form>
                    ) : t.value}
                  </td>
                  <td className="pr-2 text-ink-2">{t.file}:{t.line}</td>
                  <td>
                    {!isEditing && (
                      <Button size="sm" variant="ghost" onClick={() => { setEditing(t); setValue(t.value); setDiff(null); setNotice(null) }}>
                        Edit<span className="sr-only"> {t.name}</span>
                      </Button>
                    )}
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      )}
      {diff && (
        <pre tabIndex={0} aria-label="Applied diff" className="max-h-60 overflow-auto rounded-xl border border-border bg-panel p-3 text-[11px] focus-visible:outline focus-visible:outline-2 focus-visible:outline-primary">
          {diff}
        </pre>
      )}
    </div>
  )
}
