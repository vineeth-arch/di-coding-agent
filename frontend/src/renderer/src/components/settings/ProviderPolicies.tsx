import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowUp } from 'lucide-react'
import { Button } from '@/components/ui/Button'
import { Switch } from '@/components/ui/Switch'
import { useToast } from '@/components/ui/toast'
import {
  fetchDIFailoverPolicy,
  fetchDIProviders,
  saveDIFailoverPolicy,
  setDIProviderPolicy,
  testDIProvider,
  type ProviderView,
} from '@/lib/api/dicoding'
import { movedOrder, orderedProviders } from './providerOrder'

export function ProviderPolicies() {
  const toast = useToast()
  const qc = useQueryClient()
  const { data, isPending, error } = useQuery({ queryKey: ['di-providers'], queryFn: fetchDIProviders })
  const policy = useQuery({ queryKey: ['di-failover-policy'], queryFn: fetchDIFailoverPolicy }).data
  const testMut = useMutation({
    mutationFn: testDIProvider,
    onSuccess: (res) => toast(`${res.id}: ${res.message} (${res.latency_ms} ms)`),
    onError: (err) => toast(`Connection test error: ${String(err)}`, 'danger'),
  })
  const policyMut = useMutation({
    mutationFn: (p: ProviderView) =>
      setDIProviderPolicy(p.id, {
        enabled: p.enabled,
        paid_api_enabled: p.paid_api_enabled,
        preferred_order: p.preferred_order,
      }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['di-providers'] }),
    onError: (err) => toast(String(err), 'danger'),
  })
  const orderMut = useMutation({
    mutationFn: (preferred_order: string[]) => saveDIFailoverPolicy({ ...policy!, preferred_order }),
    onSuccess: (saved) => qc.setQueryData(['di-failover-policy'], saved),
    onError: (err) => toast(String(err), 'danger'),
  })

  if (isPending) return <p className="text-sm text-ink-2">Loading providers…</p>
  if (error) return <p role="alert" className="text-sm text-danger">{String(error)}</p>
  // Automatic switching never moves a thread to a paid API or a voice service,
  // so those have no place in the order.
  const all = data?.providers ?? []
  const usable = (p: ProviderView) => !p.paid_api && p.capabilities.join() !== 'voice'
  const switchable = all.filter(usable)
  const order = policy?.preferred_order ?? []
  const move = (id: string, step: 1 | -1) => {
    const next = movedOrder(switchable, order, id, step)
    if (next) orderMut.mutate(next)
  }

  return (
    <section className="flex flex-col gap-3" aria-labelledby="provider-use-heading">
      <div>
        <h2 id="provider-use-heading" className="text-[14px] font-semibold">Order and use</h2>
        <p className="text-[12px] text-ink-2">
          Automatic switching tries providers from the top. Paid API billing is off until you turn it on, and
          automatic switching never moves a thread to a paid API.
        </p>
      </div>
      <ol className="flex flex-col gap-3">
        {[...orderedProviders(switchable, order), ...all.filter((p) => !usable(p))].map((p, index) => (
          <li key={p.id} className="flex flex-col gap-2.5 rounded-xl border border-border bg-panel p-4">
            <div className="flex flex-wrap items-start justify-between gap-2">
              <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-2">
                  <h3 className="text-[14px] font-semibold">{p.label}</h3>
                  <span className="rounded-full bg-surface-2 px-2 py-0.5 text-[11px] text-ink-2">{p.mode}</span>
                </div>
                <p className="mt-0.5 break-words text-[12px] text-ink-2">
                  Health: <strong className="text-ink">{p.health}</strong>
                  {p.auth_method ? ` • Auth: ${p.auth_method}` : ''}
                  {p.account_identity ? ` • ${p.account_identity}` : ''}
                </p>
              </div>
              <div className="flex items-center gap-1">
                {usable(p) && policy && (
                  <>
                    <Button size="sm" variant="ghost" aria-label={`Move ${p.label} up`} title="Move up" disabled={index === 0 || orderMut.isPending} onClick={() => move(p.id, -1)}>
                      <ArrowUp size={14} />
                    </Button>
                    <Button size="sm" variant="ghost" aria-label={`Move ${p.label} down`} title="Move down" disabled={index === switchable.length - 1 || orderMut.isPending} onClick={() => move(p.id, 1)}>
                      <ArrowDown size={14} />
                    </Button>
                  </>
                )}
                <Button size="sm" variant="soft" aria-label={`Test ${p.label}`} onClick={() => testMut.mutate(p.id)}>
                  Test
                </Button>
              </div>
            </div>

            {p.error && <p className="text-[12px] text-danger [overflow-wrap:anywhere]">{p.error}</p>}
            {p.concurrency_warning && (
              <p className="rounded-lg bg-surface-2 px-2.5 py-1.5 text-[11px] text-ink-2">{p.concurrency_warning}</p>
            )}

            {usable(p) && (
              <div className="flex items-center justify-between gap-3 text-[12px]">
                <span>Use for automatic switching</span>
                <Switch
                  checked={p.enabled}
                  disabled={policyMut.isPending}
                  onChange={(enabled) => policyMut.mutate({ ...p, enabled })}
                  aria-label={`Use ${p.label} for automatic switching`}
                />
              </div>
            )}
            {p.paid_api && (
              <label className="flex items-center justify-between gap-3 rounded-lg border border-border px-3 py-2 text-[12px]">
                <span>Allow paid API billing for {p.label} (off by default)</span>
                <input
                  type="checkbox"
                  checked={p.paid_api_enabled}
                  disabled={policyMut.isPending}
                  onChange={(e) => policyMut.mutate({ ...p, paid_api_enabled: e.target.checked })}
                />
              </label>
            )}

          <div className="text-[12px] text-ink-2">
            {p.models.length > 0 ? (
              <div className="flex flex-wrap gap-1.5">
                {p.models.slice(0, 6).map((m) => (
                  <span
                    key={m.id}
                    className="rounded-md bg-surface-2 px-2 py-0.5 text-[11px] text-ink"
                    title={m.recommended_role || m.tool_support_source || ''}
                  >
                    {m.label}
                    {m.estimated_ram_gb ? ` (~${m.estimated_ram_gb}GB)` : ''}
                  </span>
                ))}
                {p.models.length > 6 && (
                  <span className="text-[11px] text-ink-3">+{p.models.length - 6} more</span>
                )}
              </div>
            ) : (
              <span>No live models discovered yet.</span>
            )}
          </div>
          </li>
        ))}
      </ol>
    </section>
  )
}
