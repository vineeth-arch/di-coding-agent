import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { SectionHeader } from '@/components/session/OverviewRuns'
import { Button } from '@/components/ui/Button'
import { SwitchRow } from '@/components/ui/Switch'
import { del, get, post, put } from '@/lib/api/client'
import type { Session } from '@/lib/api/types'

type PRWatch = {
  on: boolean
  repo?: string
  number?: number
  url?: string
  wakes_used: number
  wakes_allowed: number
  last_check?: string
  last_error?: string
  state: 'off' | 'watching' | 'waiting' | 'limit'
}

const sentence = (text: string) => text.charAt(0).toUpperCase() + text.slice(1)

// The switch that lets this thread wake when its pull request needs work.
export function PRWatchSection({ session }: { session: Session }) {
  const client = useQueryClient()
  const queryKey = ['pr-watch', session.id]
  const path = `/v1/di/pr-watch/${encodeURIComponent(session.id)}`
  const { data } = useQuery({
    queryKey,
    queryFn: () => get<PRWatch>(path),
    refetchInterval: 10_000,
    refetchOnMount: 'always',
  })
  const change = useMutation({
    mutationFn: (action: 'on' | 'off' | 'reset') =>
      action === 'on' ? put<PRWatch>(path, {}) : action === 'off' ? del<PRWatch>(path) : post<PRWatch>(`${path}/reset`, {}),
    onSuccess: (watch) => client.setQueryData(queryKey, watch),
  })

  if (!data) return null

  return (
    <section className="flex flex-col gap-1">
      <SectionHeader>Pull request</SectionHeader>
      <SwitchRow
        label="Watch this pull request"
        checked={data.on}
        disabled={change.isPending}
        onChange={(on) => change.mutate(on ? 'on' : 'off')}
      />
      <p className="px-2.5 text-[12px] leading-snug text-ink-3">
        Wakes this thread when checks fail, the branch conflicts or a reviewer comments.
      </p>
      {data.on ? (
        <div className="flex flex-col gap-0.5 px-2.5 text-[12px] leading-snug tabular-nums text-ink-2">
          <a href={data.url} target="_blank" rel="noreferrer" className="truncate rounded-sm underline underline-offset-2 hover:text-ink">
            {data.repo} #{data.number}
          </a>
          <p>
            {data.wakes_used} of {data.wakes_allowed} wake-ups used
          </p>
          <p className="text-ink-3">
            {data.last_check ? `Last check ${new Date(data.last_check).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })}` : 'Not checked yet'}
          </p>
          {data.state === 'waiting' ? <p role="status">Waiting for this thread to be free.</p> : null}
          {data.state === 'limit' ? (
            <div role="status" className="flex flex-wrap items-center justify-between gap-2">
              <span>No more wake-ups until you reset.</span>
              <Button size="sm" variant="soft" disabled={change.isPending} onClick={() => change.mutate('reset')}>
                Reset
              </Button>
            </div>
          ) : null}
        </div>
      ) : null}
      {change.error || data.last_error ? (
        <p role="alert" className="px-2.5 text-[12px] leading-snug break-words text-danger">
          {change.error ? sentence(change.error.message) : `Last check failed: ${data.last_error}`}
        </p>
      ) : null}
    </section>
  )
}
