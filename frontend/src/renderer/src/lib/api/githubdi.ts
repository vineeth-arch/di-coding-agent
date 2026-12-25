import { get, post } from './client'

export type GitHubStatus = { configured: boolean; github_login?: string; message?: string }
export type GitHubRepo = { full_name: string; default_branch: string; private: boolean; archived: boolean; html_url: string }
export type GitHubIssue = {
  number: number
  title: string
  state: string
  url: string
  body?: string
  author?: { login: string }
  labels?: Array<{ name: string }> | null
}
export type GitHubPull = {
  number: number
  title: string
  state: string
  isDraft: boolean
  headRefName: string
  baseRefName: string
  url: string
  author?: { login: string }
}
export type GitHubRun = {
  databaseId: number
  name: string
  workflowName?: string
  displayTitle?: string
  status: string
  conclusion: string
  headBranch: string
  url: string
}
export type IssuePRPlan = {
  repo: string
  issue: number
  branch: string
  base: string
  title: string
  body: string
  worktree: string
  draft: boolean
  dry_run: boolean
  pushed: boolean
  existing_pr: boolean
  pr_url?: string
}
export type NewDraftPR = { repo: string; title: string; body: string; base: string; head: string; draft: true }

const q = (params: Record<string, string | number | undefined>) => {
  const s = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) if (v !== undefined && v !== '') s.set(k, String(v))
  return s.toString()
}

export const fetchGitHubStatus = (signal?: AbortSignal) => get<GitHubStatus>('/v1/github/status', { signal })
export const fetchGitHubRepos = (signal?: AbortSignal) => get<{ repos: GitHubRepo[] | null }>('/v1/github/repos', { signal })
export const fetchGitHubIssues = (repo: string, state: string, labels: string, signal?: AbortSignal, limit = 30) =>
  get<{ issues: GitHubIssue[] | null }>(`/v1/github/issues?${q({ repo, state, labels, limit })}`, { signal })
export const fetchGitHubIssue = (repo: string, number: number, signal?: AbortSignal) =>
  get<GitHubIssue>(`/v1/github/issue?${q({ repo, number })}`, { signal })
export const fetchGitHubPulls = (repo: string, signal?: AbortSignal, state = 'open', limit = 30) =>
  get<{ pulls: GitHubPull[] | null }>(`/v1/github/pulls?${q({ repo, state, limit })}`, { signal })
export const createDraftPR = (body: NewDraftPR) => post<{ url: string }>('/v1/github/pulls', body)
// Exactly one of branch / pr is sent; the server rejects both.
export const fetchGitHubRuns = (repo: string, target: { branch: string } | { pr: number }, signal?: AbortSignal, limit = 20) =>
  get<{ runs: GitHubRun[] | null }>(`/v1/github/actions/runs?${q({ repo, limit, ...target })}`, { signal })
export const planIssuePR = (project: string, issue: number, execute = false) =>
  post<IssuePRPlan>('/v1/github/issue-pr', { project, issue, ...(execute ? { execute: true } : {}) })
export const openIssuePR = (project: string, issue: number) =>
  post<IssuePRPlan>('/v1/github/issue-pr/open', { project, issue })
