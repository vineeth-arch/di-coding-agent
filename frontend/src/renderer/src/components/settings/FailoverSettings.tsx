import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button } from '@/components/ui/Button'
import { useToast } from '@/components/ui/toast'
import { fetchDIFailoverPolicy, saveDIFailoverPolicy, type FailoverPolicy } from '@/lib/api/dicoding'
import { routingModes } from './providerOrder'
import { useShowAdvancedPages } from './sections'

export function FailoverSettings() {
  const toast = useToast()
  const qc = useQueryClient()
  const [advanced] = useShowAdvancedPages()
  const policy = useQuery({ queryKey: ['di-failover-policy'], queryFn: fetchDIFailoverPolicy }).data
  const save = useMutation({
    mutationFn: (next: FailoverPolicy) => saveDIFailoverPolicy(next),
    onSuccess: (saved) => qc.setQueryData(['di-failover-policy'], saved),
    onError: (err) => toast(String(err), 'danger'),
  })
  if (!policy) return null

  return (
    <section className="rounded-xl border border-border bg-panel p-4" aria-labelledby="failover-heading">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <div>
          <h2 id="failover-heading" className="text-[14px] font-semibold">Automatic switching</h2>
          <p className="text-[12px] text-ink-2">What happens to a thread when its provider hits a limit.</p>
        </div>
        <Button
          size="sm"
          variant={policy.stopped ? 'primary' : 'danger'}
          onClick={() => save.mutate({ ...policy, stopped: !policy.stopped })}
        >
          {policy.stopped ? 'Resume automatic switching' : 'Pause automatic switching'}
        </Button>
      </div>
      <div className="grid gap-3 md:grid-cols-2">
        <label className="flex flex-col gap-1 text-[12px]">
          <span className="text-ink-2">When a limit is hit</span>
          <select
            value={policy.mode}
            onChange={(e) => save.mutate({ ...policy, mode: e.target.value })}
            className="min-w-0 rounded-lg border border-border bg-bg px-3 py-2 text-[13px] text-ink"
          >
            {routingModes(policy.mode, advanced).map((m) => (
              <option key={m.id} value={m.id}>
                {m.label}
              </option>
            ))}
          </select>
        </label>
        {/* It only filters anything once paid fallback was allowed through the API. */}
        {policy.paid_api_enabled && (
          <label className="flex items-center justify-between gap-3 rounded-lg border border-border bg-bg px-3 py-2 text-[12px]">
            <span>Never switch to a paid API</span>
            <input
              type="checkbox"
              checked={policy.subscription_only}
              onChange={(e) => save.mutate({ ...policy, subscription_only: e.target.checked })}
            />
          </label>
        )}
        <label className="flex items-center justify-between gap-3 rounded-lg border border-border bg-bg px-3 py-2 text-[12px]">
          <span className="flex flex-col">
            <span>Switch before a limit runs out</span>
            <span className="text-[11px] text-ink-3">After a turn ends at the handoff level, move the thread to the next provider.</span>
          </span>
          <input
            type="checkbox"
            checked={Boolean(policy.proactive_handoff)}
            onChange={(e) => save.mutate({ ...policy, proactive_handoff: e.target.checked })}
          />
        </label>
        <label className="flex items-center justify-between gap-3 rounded-lg border border-border bg-bg px-3 py-2 text-[12px]">
          <span className="flex flex-col">
            <span>Continue automatically when a limit resets</span>
            <span className="text-[11px] text-ink-3">If no other provider can take over, the thread continues once by itself.</span>
          </span>
          <input
            type="checkbox"
            checked={policy.resume_after_reset !== false}
            onChange={(e) => save.mutate({ ...policy, resume_after_reset: e.target.checked })}
          />
        </label>
      </div>
    </section>
  )
}
