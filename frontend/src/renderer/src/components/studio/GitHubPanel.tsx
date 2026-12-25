import { useMutation, useQuery } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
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
import { githubError, parseNumber, validRepo } from './panelUtils'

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

function ExtLink({ href, children }: { href: string; children: ReactNode }) {
  return <a href={href} target="_blank" rel="noreferrer noopener" className="text-primary underline">{children}</a>
}

export function GitHubPanel() {
  const status = useQuery({ queryKey: ['gh-status'], queryFn: fetchGitHubStatus })
  const signedIn = status.data?.configured === true
  const repos = useQuery({ queryKey: ['gh-repos'], queryFn: fetchGitHubRepos, enabled: signedIn })
  const [repo, setRepo] = useState('')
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
              <select className={`${INPUT} w-72`} value={repos.data?.repos?.some((r) => r.full_name === repo) ? repo : ''} onChange={(e) => e.target.value && setRepo(e.target.value)}>
                <option value="">Pick a repository…</option>
                {(repos.data?.repos ?? []).map((r) => <option key={r.full_name} value={r.full_name}>{r.full_name}{r.private ? ' (private)' : ''}</option>)}
              </select>
            </label>
            <label className="flex flex-col gap-1 text-[12px]">
              Or type owner/name
              <input className={`${INPUT} w-60`} value={repo} onChange={(e) => setRepo(e.target.value.trim())} placeholder="owner/name" />
            </label>
          </div>
          {repos.isPending && <p className="text-sm text-ink-2">Loading repositories…</p>}
          <Err error={repos.error} />
          {repo && !ready && <p className="text-[12px] text-ink-2">Enter the repository as owner/name.</p>}
          {ready && (
            <>
              <Issues repo={repo} />
              <Pulls repo={repo} />
              <Runs repo={repo} />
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
  const list = useQuery({ queryKey: ['gh-issues', repo, applied], queryFn: () => fetchGitHubIssues(repo, applied.state, applied.labels) })
  const one = useQuery({ queryKey: ['gh-issue', repo, selected], queryFn: () => fetchGitHubIssue(repo, selected as number), enabled: selected !== null })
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
      {list.isPending && <p className="text-sm text-ink-2">Loading issues…</p>}
      <Err error={list.error} />
      {list.data && items.length === 0 && <p className="text-sm text-ink-2">No issues match.</p>}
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
        <div className={`${CARD} space-y-1`} aria-busy={one.isPending}>
          {one.isPending && <p className="text-ink-2">Loading issue…</p>}
          <Err error={one.error} />
          {one.data && (
            <>
              <p className="text-[13px] font-medium">#{one.data.number} {one.data.title} <ExtLink href={one.data.url}>Open on GitHub</ExtLink></p>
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
  const list = useQuery({ queryKey: ['gh-pulls', repo], queryFn: () => fetchGitHubPulls(repo) })
  const [open, setOpen] = useState(false)
  const [form, setForm] = useState({ title: '', body: '', base: '', head: '' })
  const [created, setCreated] = useState<string | null>(null)
  const create = useMutation({
    mutationFn: () => createDraftPR({ repo, ...form, title: form.title.trim(), base: form.base.trim(), head: form.head.trim(), draft: true }),
    onSuccess: (res) => { setCreated(res.url); setOpen(false); setForm({ title: '', body: '', base: '', head: '' }); void list.refetch() },
  })
  const set = (k: keyof typeof form) => (e: { target: { value: string } }) => setForm({ ...form, [k]: e.target.value })
  const items = list.data?.pulls ?? []
  const complete = form.title.trim() && form.base.trim() && form.head.trim()
  return (
    <Section title="Pull requests">
      {list.isPending && <p className="text-sm text-ink-2">Loading pull requests…</p>}
      <Err error={list.error} />
      {list.data && items.length === 0 && <p className="text-sm text-ink-2">No open pull requests.</p>}
      <ul className="space-y-1">
        {items.map((p) => (
          <li key={p.number} className={CARD}>
            <span className="font-mono text-ink-2">#{p.number}</span> {p.title}
            <span className="ml-2 rounded-full bg-surface-2 px-2 py-0.5 text-ink-2">{p.isDraft ? 'draft' : p.state}</span>
            <span className="block text-ink-2">{p.headRefName} into {p.baseRefName} · <ExtLink href={p.url}>Open</ExtLink></span>
          </li>
        ))}
      </ul>
      {created && <p role="status" className="text-[12px]">Draft PR created: <ExtLink href={created}>{created}</ExtLink></p>}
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
  const runs = useQuery({ queryKey: ['gh-runs', repo, target], queryFn: () => fetchGitHubRuns(repo, target as { branch: string } | { pr: number }), enabled: target !== null })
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
      {runs.isFetching && <p className="text-sm text-ink-2">Loading runs…</p>}
      <Err error={runs.error} />
      {runs.data && items.length === 0 && <p className="text-sm text-ink-2">No runs found.</p>}
      <ul className="space-y-1">
        {items.map((r) => (
          <li key={r.databaseId} className={CARD}>
            {r.workflowName || r.name} · {r.displayTitle}
            <span className="ml-2 rounded-full bg-surface-2 px-2 py-0.5 text-ink-2">{r.status}</span>
            <span className="ml-1 rounded-full bg-surface-2 px-2 py-0.5 text-ink-2">{r.conclusion || 'no conclusion yet'}</span>
            <span className="ml-2"><ExtLink href={r.url}>Open</ExtLink></span>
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
      {plan.pr_url && <><dt className="text-ink-2">PR</dt><dd><ExtLink href={plan.pr_url}>{plan.pr_url}</ExtLink>{plan.existing_pr ? ' (already existed)' : ''}</dd></>}
    </dl>
  )
}

function IssueToPR() {
  const projects = useQuery(projectsQuery)
  const [project, setProject] = useState('')
  const [issueText, setIssueText] = useState('')
  const issue = parseNumber(issueText)
  const [plan, setPlan] = useState<IssuePRPlan | null>(null)
  const [opened, setOpened] = useState<IssuePRPlan | null>(null)
  const reset = () => { setPlan(null); setOpened(null); dry.reset(); exec.reset(); open.reset() }
  const dry = useMutation({ mutationFn: () => planIssuePR(project, issue as number), onSuccess: (p) => { setPlan(p); setOpened(null) } })
  const exec = useMutation({ mutationFn: () => planIssuePR(project, issue as number, true), onSuccess: setPlan })
  const open = useMutation({ mutationFn: () => openIssuePR(project, issue as number), onSuccess: setOpened })
  const busy = dry.isPending || exec.isPending || open.isPending
  const ok = project !== '' && issue !== null
  return (
    <Section title="Issue to PR">
      <div className="flex flex-wrap items-end gap-3">
        <label className="flex flex-col gap-1 text-[12px]">Project
          <select className={`${INPUT} w-60`} value={project} onChange={(e) => { setProject(e.target.value); reset() }}>
            <option value="">Select a project…</option>
            {(projects.data ?? []).map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
          </select>
        </label>
        <label className="flex flex-col gap-1 text-[12px]">Issue number
          <input className={`${INPUT} w-28`} inputMode="numeric" value={issueText} onChange={(e) => { setIssueText(e.target.value); reset() }} />
        </label>
        <Button size="sm" variant="soft" disabled={!ok || busy} onClick={() => dry.mutate()}>{dry.isPending ? 'Planning…' : 'Plan'}</Button>
      </div>
      <Err error={dry.error} />
      {plan && (
        <>
          <PlanView plan={plan} />
          <div className="flex gap-2">
            <Button size="sm" variant="soft" disabled={!ok || busy || !plan.dry_run} onClick={() => exec.mutate()}>
              {exec.isPending ? 'Creating…' : plan.dry_run ? 'Create worktree' : 'Worktree ready'}
            </Button>
            <Button size="sm" variant="soft" disabled={!ok || busy || plan.dry_run} onClick={() => open.mutate()}>
              {open.isPending ? 'Opening…' : 'Open draft PR'}
            </Button>
          </div>
          {plan.dry_run && <p className="text-[12px] text-ink-2">Dry run: nothing has been created yet. Commit your changes in the worktree before opening the PR.</p>}
        </>
      )}
      <Err error={exec.error} />
      <Err error={open.error} />
      {opened?.pr_url && <p role="status" className="text-[12px]">Draft PR: <ExtLink href={opened.pr_url}>{opened.pr_url}</ExtLink></p>}
    </Section>
  )
}
