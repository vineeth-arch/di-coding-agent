import { post } from '@/lib/api/client'

export type InspectDescriptor = {
  tag: string
  id: string
  classes: string[]
  text: string
  dataSource?: string
}

export type InspectCandidate = { file: string; line: number; score: number; snippet: string }
export type InspectResult = {
  source?: { file: string; line: number; column?: number }
  candidates: InspectCandidate[]
  truncated?: boolean
}

export function inspectElement(projectId: string, descriptor: InspectDescriptor, signal?: AbortSignal): Promise<InspectResult> {
  return post<InspectResult>(`/v1/di/projects/${encodeURIComponent(projectId)}/design/inspect`, descriptor, signal)
}
