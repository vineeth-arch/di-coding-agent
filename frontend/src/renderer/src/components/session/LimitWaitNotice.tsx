import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Clock3 } from 'lucide-react'
import { del, get } from '@/lib/api/client'

const path = (sessionId: string) => `/v1/di/failover/waits/${encodeURIComponent(sessionId)}`

function when(at: Date): string {
  const time = at.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })
  if (at.toDateString() === new Date().toDateString()) return time
  return `${time} on ${at.toLocaleDateString(undefined, { weekday: 'short', day: 'numeric', month: 'short' })}`
}

export function LimitWaitNotice({ sessionId }: { sessionId: string }) {
  const client = useQueryClient()
  const queryKey = ['limit-wait', sessionId]
  const { data } = useQuery({
    queryKey,
    queryFn: () => get<{ resume_at?: string; reason?: 'network' }>(path(sessionId)),
    refetchInterval: 10_000,
    refetchOnMount: 'always',
  })
  const cancel = useMutation({
    mutationFn: () => del(path(sessionId)),
    onSuccess: () => client.setQueryData(queryKey, {}),
  })

  if (!data?.resume_at) return null

  return (
    <div role="status" className="mb-2 flex items-center gap-2 rounded-control bg-accent-soft px-3 py-1.5 text-[12px] tabular-nums text-accent-strong ring-1 ring-accent/25">
      <Clock3 size={13} aria-hidden className="shrink-0" />
      <span className="min-w-0 flex-1">
        {data.reason === 'network' ? 'Waiting for the network. This chat retries' : 'Usage limit reached. This chat continues'} at{' '}
        {when(new Date(data.resume_at))}.
        {cancel.isError ? ' Cancel failed, try again.' : ''}
      </span>
      <button
        type="button"
        disabled={cancel.isPending}
        onClick={() => cancel.mutate()}
        className="shrink-0 cursor-pointer rounded-control px-2 py-0.5 font-medium underline-offset-2 hover:underline disabled:opacity-50"
      >
        Cancel
      </button>
    </div>
  )
}
