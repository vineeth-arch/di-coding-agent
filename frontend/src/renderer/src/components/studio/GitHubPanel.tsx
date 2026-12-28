import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useRef, useState, type ReactNode } from 'react'
import { Button } from '@/components/ui/Button'
import {
  createDraftPR,
  fetchGitHubIssue,
  fetchGitHubIssues,
  fetchGitHubPulls,
  fetchGitHubRepos,
  fetchGitHubRuns,
  fetchGitHubStatus,
  openIssuePR,
  planIssuePR,
  type IssuePRPlan,
} from '@/lib/api/githubdi'
import { projectsQuery } from '@/lib/api/projects'
import { githubError, parseNumber, safeHttpUrl, validRepo } from './panelUtils'

const INPUT = 'rounded-lg border border-border bg-bg px-3 py-2 text-[13px] text-ink focus-visible:outline focus-visible:outline-2 focus-visible:outline-primary'
const CARD = 'rounded-xl border border-border bg-panel p-3 text-[12px]'

function Err({ error }: { error: unknown }) {
  return error ? <p role="alert" className="text-[12px] text-danger">{githubError(error)}</p> : null
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="space-y-2">
      <h3 className="text-[13px] font-semibold">{title}</h3>
      {children}
    </div>
  )
}

// Only http(s) URLs become links; anything else is shown as plain text.
function ExtLink({ href, label, children }: { href: string; label?: string; children: ReactNode }) {
  const safe = safeHttpUrl(href)
  if (!safe) return <span>{children}</span>
  return (
    <a href={safe} target="_blank" rel="noreferrer noopener" className="text-primary underline">
      {children}{label && <span className="sr-only"> ({label})</span>}
    </a>
  )
}

export function GitHubPanel() {
  const status = useQuery({ queryKey: ['gh-status'], queryFn: ({ signal }) => fetchGitHubStatus(signal) })
  const signedIn = status.data?.configured === true
  const repos = useQuery({ queryKey: ['gh-repos'], queryFn: ({ signal }) => fetchGitHubRepos(signal), enabled: signedIn })
  const [repo, setRepo] = useState('')
  const [repoText, setRepoText] = useState('')
  const applyRepo = (v: string) => { setRepo(v.trim()); setRepoText(v.trim()) }
  const ready = validRepo(repo)
  return (
    <section className="space-y-5" aria-labelledby="github-heading">
      <h2 id="github-heading" className="text-sm font-semibold">GitHub</h2>
      {status.isPending && <p className="text-sm text-ink-2">Checking GitHub sign-in…</p>}
      <Err error={status.error} />
      {status.data && !signedIn && (
        <p role="status" className="text-sm text-ink-2">
          Not signed in to GitHub. Run <code className="font-mono">gh auth login</code> in Terminal, then reopen this tab.
          {status.data.message ? ` (${status.data.message})` : ''}
        </p>
      )}
      {signedIn && (
        <>
          <p className="text-[12px] text-ink-2">Signed in as {status.data?.github_login}</p>
          <div className="flex flex-wrap items-end gap-3">
            <label className="flex flex-col gap-1 text-[12px]">
              Repository
              <select className={`${INPUT} w-72`} value={repos.data?.repos?.some((r) => r.full_name === repo) ? repo : ''} onChange={(e) => e.target.value && applyRepo(e.target.value)}>
                <option value="">Pick a repository…</option>
                {(repos.data?.repos ?? []).map((r) => <option key={r.full_name} value={r.full_name}>{r.full_name}{r.private ? ' (private)' : ''}</option>)}
              </select>
            </label>
            <form className="flex flex-col gap-1 text-[12px]" onSubmit={(e) => { e.preventDefault(); applyRepo(repoText) }}>
              <label className="flex flex-col gap-1">
                Or type owner/name
                <input className={`${INPUT} w-60`} value={repoText} onChange={(e) => setRepoText(e.target.value)} onBlur={() => applyRepo(repoText)} placeholder="owner/name" />
              </label>
            </form>
          </div>
          <div aria-live="polite">
            {repos.isPending && <p className="text-sm text-ink-2">Loading repositories…</p>}
            {repos.data && (repos.data.repos ?? []).length === 0 && <p className="text-sm text-ink-2">No repositories found. You can still type owner/name.</p>}
          </div>
          <Err error={repos.error} />
          {repoText.trim() && !validRepo(repoText) && <p className="text-[12px] text-ink-2">Enter the repository as owner/name.</p>}
          {ready && (
            <>
              <Issues key={`issues-${repo}`} repo={repo} />
              <Pulls key={`pulls-${repo}`} repo={repo} />
              <Runs key={`runs-${repo}`} repo={repo} />
            </>
          )}
          <IssueToPR />
        </>
      )}
    </section>
  )
}

function Issues({ repo }: { repo: string }) {
  const [state, setState] = useState('open')
  const [labels, setLabels] = useState('')
  const [applied, setApplied] = useState({ state: 'open', labels: '' })
  const [selected, setSelected] = useState<number | null>(null)
  const list = useQuery({ queryKey: ['gh-issues', repo, applied], queryFn: ({ signal }) => fetchGitHubIssues(repo, applied.state, applied.labels, signal) })
  const one = useQuery({ queryKey: ['gh-issue', repo, selected], queryFn: ({ signal }) => fetchGitHubIssue(repo, selected as number, signal), enabled: selected !== null })
  const items = list.data?.issues ?? []
  return (
    <Section title="Issues">
      <form className="flex flex-wrap items-end gap-2" onSubmit={(e) => { e.preventDefault(); setApplied({ state, labels: labels.trim() }) }}>
        <label className="flex flex-col gap-1 text-[12px]">State
          <select className={INPUT} value={state} onChange={(e) => setState(e.target.value)}>
            <option value="open">open</option><option value="closed">closed</option><option value="all">all</option>
          </select>
        </label>
        <label className="flex flex-col gap-1 text-[12px]">Labels (comma separated)
          <input className={`${INPUT} w-52`} value={labels} onChange={(e) => setLabels(e.target.value)} />
        </label>
        <Button type="submit" size="sm" variant="soft">Apply</Button>
      </form>
      <div aria-live="polite">
        {list.isPending && <p className="text-sm text-ink-2">Loading issues…</p>}
        {list.data && items.length === 0 && <p className="text-sm text-ink-2">No issues match.</p>}
      </div>
      <Err error={list.error} />
      <ul className="space-y-1">
        {items.map((i) => (
          <li key={i.number} className={`${CARD} flex items-center justify-between gap-2`}>
            <span className="min-w-0"><span className="font-mono text-ink-2">#{i.number}</span> {i.title}
              <span className="ml-2 rounded-full bg-surface-2 px-2 py-0.5 text-ink-2">{i.state}</span>
              {(i.labels ?? []).map((l) => <span key={l.name} className="ml-1 rounded-full bg-surface-2 px-2 py-0.5 text-ink-2">{l.name}</span>)}
            </span>
            <Button size="sm" variant="ghost" onClick={() => setSelected(i.number)}>View<span className="sr-only"> issue #{i.number}</span></Button>
          </li>
        ))}
      </ul>
      {selected !== null && (
        <div className={`${CARD} space-y-1`} aria-busy={one.isPending} aria-live="polite">
          {one.isPending && <p className="text-ink-2">Loading issue…</p>}
          <Err error={one.error} />
          {one.data && (
            <>
              <p className="text-[13px] font-medium">#{one.data.number} {one.data.title} <ExtLink href={one.data.url} label={`issue #${one.data.number}`}>Open on GitHub</ExtLink></p>
              <p className="text-ink-2">{one.data.state}{one.data.author ? ` · ${one.data.author.login}` : ''}</p>
              <pre tabIndex={0} aria-label="Issue body" className="max-h-60 overflow-auto whitespace-pre-wrap text-[11px]">{one.data.body || '(no description)'}</pre>
            </>
          )}
          <Button size="sm" variant="ghost" onClick={() => setSelected(null)}>Close</Button>
        </div>
      )}
    </Section>
  )
}

function Pulls({ repo }: { repo: string }) {
  const list = useQuery({ queryKey: ['gh-pulls', repo], queryFn: ({ signal }) => fetchGitHubPulls(repo, signal) })
  const [open, setOpen] = useState(false)
  const [form, setForm] = useState({ title: '', body: '', base: '', head: '' })
  const [created, setCreated] = useState<string | null>(null)
  const create = useMutation({
    mutationFn: () => createDraftPR({ repo, ...form, title: form.title.trim(), base: form.base.trim(), head: form.head.trim(), draft: true }),
    onSuccess: (res) => { setCreated(res.url); setOpen(false); setForm({ title: '', body: '', base: '', head: '' }); void list.refetch() },
  })
  const set = (k: keyof typeof form) => (e: { target: { value: string } }) => setForm((f) => ({ ...f, [k]: e.target.value }))
  const items = list.data?.pulls ?? []
  const complete = form.title.trim() && form.base.trim() && form.head.trim()
  return (
    <Section title="Pull requests">
      <div aria-live="polite">
        {list.isPending && <p className="text-sm text-ink-2">Loading pull requests…</p>}
        {list.data && items.length === 0 && <p className="text-sm text-ink-2">No open pull requests.</p>}
      </div>
      <Err error={list.error} />
      <ul className="space-y-1">
        {items.map((p) => (
          <li key={p.number} className={CARD}>
            <span className="font-mono text-ink-2">#{p.number}</span> {p.title}
            <span className="ml-2 rounded-full bg-surface-2 px-2 py-0.5 text-ink-2">{p.isDraft ? 'draft' : p.state}</span>
            <span className="block text-ink-2">{p.headRefName} into {p.baseRefName}{safeHttpUrl(p.url) && <> · <ExtLink href={p.url} label={`PR #${p.number}`}>Open</ExtLink></>}</span>
          </li>
        ))}
      </ul>
      {created && <p role="status" aria-live="polite" className="text-[12px]">Draft PR created: <ExtLink href={created}>{created}</ExtLink></p>}
      {!open && <Button size="sm" variant="soft" onClick={() => { create.reset(); setOpen(true) }}>New draft PR</Button>}
      {open && (
        <form className={`${CARD} space-y-2`} onSubmit={(e) => { e.preventDefault(); create.mutate() }}>
          <label className="flex flex-col gap-1">Title<input className={INPUT} value={form.title} onChange={set('title')} required /></label>
          <div className="flex gap-2">
            <label className="flex flex-1 flex-col gap-1">Base branch<input className={INPUT} value={form.base} onChange={set('base')} placeholder="main" required /></label>
            <label className="flex flex-1 flex-col gap-1">Head branch<input className={INPUT} value={form.head} onChange={set('head')} required /></label>
          </div>
          <label className="flex flex-col gap-1">Description<textarea className={INPUT} rows={4} value={form.body} onChange={set('body')} /></label>
          <Err error={create.error} />
          <div className="flex gap-2">
            <Button type="submit" size="sm" variant="soft" disabled={create.isPending || !complete}>{create.isPending ? 'Creating…' : 'Create draft PR'}</Button>
            <Button type="button" size="sm" variant="ghost" onClick={() => setOpen(false)}>Cancel</Button>
          </div>
        </form>
      )}
    </Section>
  )
}

function Runs({ repo }: { repo: string }) {
  const [mode, setMode] = useState<'branch' | 'pr'>('branch')
  const [value, setValue] = useState('')
  const [target, setTarget] = useState<{ branch: string } | { pr: number } | null>(null)
  const runs = useQuery({ queryKey: ['gh-runs', repo, target], queryFn: ({ signal }) => fetchGitHubRuns(repo, target as { branch: string } | { pr: number }, signal), enabled: target !== null })
  const parsed = mode === 'pr' ? parseNumber(value) : value.trim() || null
  const items = runs.data?.runs ?? []
  return (
    <Section title="Actions">
      <form
        className="flex flex-wrap items-end gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          if (parsed === null) return
          setTarget(mode === 'pr' ? { pr: parsed as number } : { branch: parsed as string })
        }}
      >
        <label className="flex flex-col gap-1 text-[12px]">Runs for
          <select className={INPUT} value={mode} onChange={(e) => { setMode(e.target.value as 'branch' | 'pr'); setValue(''); setTarget(null) }}>
            <option value="branch">a branch</option><option value="pr">a pull request</option>
          </select>
        </label>
        <label className="flex flex-col gap-1 text-[12px]">{mode === 'pr' ? 'PR number' : 'Branch name'}
          <input className={`${INPUT} w-48`} value={value} onChange={(e) => setValue(e.target.value)} />
        </label>
        <Button type="submit" size="sm" variant="soft" disabled={parsed === null}>Show runs</Button>
      </form>
      <div aria-live="polite">
        {runs.isFetching && <p className="text-sm text-ink-2">Loading runs…</p>}
        {runs.data && !runs.isFetching && items.length === 0 && <p className="text-sm text-ink-2">No runs found.</p>}
      </div>
      <Err error={runs.error} />
      <ul className="space-y-1">
        {items.map((r) => (
          <li key={r.databaseId} className={CARD}>
            {[r.workflowName || r.name, r.displayTitle].filter(Boolean).join(' · ')}
            <span className="ml-2 rounded-full bg-surface-2 px-2 py-0.5 text-ink-2">{r.status}</span>
            <span className="ml-1 rounded-full bg-surface-2 px-2 py-0.5 text-ink-2">{r.conclusion || 'no conclusion yet'}</span>
            {safeHttpUrl(r.url) && <span className="ml-2"><ExtLink href={r.url} label={`run ${r.workflowName || r.name}`}>Open</ExtLink></span>}
          </li>
        ))}
      </ul>
    </Section>
  )
}

function PlanView({ plan }: { plan: IssuePRPlan }) {
  return (
    <dl className={`${CARD} grid grid-cols-[auto_1fr] gap-x-3 gap-y-1`}>
      <dt className="text-ink-2">Branch</dt><dd className="font-mono">{plan.branch}</dd>
      <dt className="text-ink-2">Base</dt><dd className="font-mono">{plan.base}</dd>
      <dt className="text-ink-2">Title</dt><dd>{plan.title}</dd>
      <dt className="text-ink-2">Worktree</dt><dd className="font-mono break-all">{plan.worktree}</dd>
      {plan.pr_url && <><dt className="text-ink-2">PR</dt><dd><ExtLink href={plan.pr_url} label="pull request">{plan.pr_url}</ExtLink>{plan.existing_pr ? ' (already existed)' : ''}</dd></>}
    </dl>
  )
}

type Planned = { project: string; issue: number; plan: IssuePRPlan }

function IssueToPR() {
  const qc = useQueryClient()
  const projects = useQuery(projectsQuery)
  const [project, setProject] = useState('')
  const [issueText, setIssueText] = useState('')
  const issue = parseNumber(issueText)
  // The plan remembers the project and issue it was made for; later steps use these, never the live inputs.
  const [planned, setPlanned] = useState<Planned | null>(null)
  const [opened, setOpened] = useState<IssuePRPlan | null>(null)
  const live = useRef({ project, issue })
  live.current = { project, issue }
  const dry = useMutation({
    mutationFn: (v: { project: string; issue: number }) => planIssuePR(v.project, v.issue),
    onSuccess: (plan, v) => {
      if (live.current.project !== v.project || live.current.issue !== v.issue) return
      setPlanned({ ...v, plan })
      setOpened(null)
    },
  })
  const exec = useMutation({
    mutationFn: (v: { project: string; issue: number }) => planIssuePR(v.project, v.issue, true),
    onSuccess: (plan, v) => setPlanned({ ...v, plan }),
  })
  const open = useMutation({
    mutationFn: (v: { project: string; issue: number }) => openIssuePR(v.project, v.issue),
    onSuccess: (plan) => {
      setOpened(plan)
      void qc.invalidateQueries({ queryKey: ['gh-pulls'] })
    },
  })
  const reset = () => { setPlanned(null); setOpened(null); dry.reset(); exec.reset(); open.reset() }
  const busy = dry.isPending || exec.isPending || open.isPending
  const list = projects.data ?? []
  const ok = project !== '' && issue !== null && projects.isSuccess && list.length > 0
  const plan = planned?.plan
  return (
    <Section title="Issue to PR">
      <div className="flex flex-wrap items-end gap-3">
        <label className="flex flex-col gap-1 text-[12px]">Project
          <select className={`${INPUT} w-60`} value={project} disabled={busy || !projects.isSuccess || list.length === 0} onChange={(e) => { setProject(e.target.value); reset() }}>
            <option value="">{projects.isPending ? 'Loading projects…' : list.length === 0 ? 'No projects' : 'Select a project…'}</option>
            {list.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
          </select>
        </label>
        <label className="flex flex-col gap-1 text-[12px]">Issue number
          <input className={`${INPUT} w-28`} inputMode="numeric" disabled={busy} value={issueText} onChange={(e) => { setIssueText(e.target.value); reset() }} />
        </label>
        <Button size="sm" variant="soft" disabled={!ok || busy} onClick={() => dry.mutate({ project, issue: issue as number })}>{dry.isPending ? 'Planning…' : 'Plan'}</Button>
      </div>
      <div aria-live="polite">
        {projects.isPending && <p className="text-sm text-ink-2">Loading projects…</p>}
        {projects.isSuccess && list.length === 0 && <p className="text-sm text-ink-2">No projects yet.</p>}
      </div>
      <Err error={projects.error} />
      <Err error={dry.error} />
      {planned && plan && (
        <div aria-live="polite" className="space-y-2">
          <PlanView plan={plan} />
          <div className="flex gap-2">
            <Button size="sm" variant="soft" disabled={busy || !plan.dry_run} onClick={() => exec.mutate({ project: planned.project, issue: planned.issue })}>
              {exec.isPending ? 'Creating…' : plan.dry_run ? 'Create worktree' : 'Worktree ready'}
            </Button>
            <Button size="sm" variant="soft" disabled={busy || plan.dry_run || opened !== null} onClick={() => open.mutate({ project: planned.project, issue: planned.issue })}>
              {open.isPending ? 'Opening…' : opened ? 'PR opened' : 'Open draft PR'}
            </Button>
          </div>
          {plan.dry_run && <p className="text-[12px] text-ink-2">Dry run: nothing has been created yet.</p>}
          {!plan.dry_run && !opened && <p className="text-[12px] text-ink-2">Commit your changes in the worktree before opening the PR.</p>}
        </div>
      )}
      <Err error={exec.error} />
      <Err error={open.error} />
      {opened?.pr_url && <p role="status" aria-live="polite" className="text-[12px]">Draft PR: <ExtLink href={opened.pr_url} label="pull request">{opened.pr_url}</ExtLink></p>}
    </Section>
  )
}
