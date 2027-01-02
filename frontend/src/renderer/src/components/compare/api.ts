import { queryOptions } from '@tanstack/react-query'
import { get, post, put } from '@/lib/api/client'

export interface CompareChoice {
  agent: string
  model?: string
  model_provider?: string
  reasoning_effort?: string
  thread_id?: string
  error?: string
  deleted?: boolean
}

export interface Comparison {
  id: string
  prompt: string
  choices: CompareChoice[]
  kept_thread_id?: string
  created_at: string
}

const base = '/v1/di/compare'
const path = (id: string) => `${base}/${encodeURIComponent(id)}`

export const createComparison = (body: { id: string; prompt: string; directory: string; choices: CompareChoice[] }) =>
  post<Comparison>(base, body)
export const setComparisonChoice = (id: string, index: number, result: { thread_id?: string; error?: string }) =>
  put<Comparison>(`${path(id)}/choices/${index}`, result)
export const keepComparisonThread = (id: string, threadId: string) => put<Comparison>(`${path(id)}/kept`, { thread_id: threadId })

export const comparisonQuery = (id: string) =>
  queryOptions({ queryKey: ['di-compare', id], queryFn: () => get<Comparison>(path(id)) })
export const comparisonsQuery = (threadId = '') =>
  queryOptions({
    queryKey: ['di-compare', 'list', threadId],
    queryFn: () => get<Comparison[]>(threadId ? `${base}?thread=${encodeURIComponent(threadId)}` : base),
  })
