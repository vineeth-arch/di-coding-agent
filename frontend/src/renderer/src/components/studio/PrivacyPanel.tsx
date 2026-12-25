import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { fetchDIPrivacy, fetchDIPrivacyAudit, setDIPrivacy } from '@/lib/api/dicoding'
import { errorMessage } from './panelUtils'

const FOCUS = 'focus-visible:outline focus-visible:outline-2 focus-visible:outline-primary'

export function PrivacyPanel() {
  const qc = useQueryClient()
  const policy = useQuery({ queryKey: ['di-privacy'], queryFn: fetchDIPrivacy })
  const audit = useQuery({ queryKey: ['di-privacy-audit'], queryFn: () => fetchDIPrivacyAudit(50) })
  const toggle = useMutation({
    mutationFn: setDIPrivacy,
    onSuccess: (p) => {
      qc.setQueryData(['di-privacy'], p)
      qc.invalidateQueries({ queryKey: ['di-privacy-audit'] })
    },
    onError: () => qc.invalidateQueries({ queryKey: ['di-privacy'] }),
  })
  const entries = audit.data?.entries ?? []

  return (
    <section className="space-y-4" aria-labelledby="privacy-heading">
      <h2 id="privacy-heading" className="text-sm font-semibold">Private Mode</h2>
      {policy.isPending && <p className="text-sm text-ink-2">Loading privacy policy…</p>}
      {policy.error && <p role="alert" className="text-sm text-danger">{errorMessage(policy.error)}</p>}
      {policy.data && (
        <div className="space-y-2 rounded-xl border border-border bg-panel p-4">
          <div className="flex items-center gap-2 text-[13px]">
            <label className="flex items-center gap-2">
              <input
                type="checkbox"
                className={FOCUS}
                checked={policy.data.enabled}
                disabled={toggle.isPending}
                onChange={(e) => toggle.mutate(e.target.checked)}
              />
              <span>Private Mode</span>
            </label>
            <span role="status" className="text-ink-2">{policy.data.enabled ? 'On' : 'Off'}</span>
          </div>
          <p className="text-[12px] text-ink-2">{policy.data.limitation}</p>
          {toggle.error && <p role="alert" className="text-[12px] text-danger">{errorMessage(toggle.error)}</p>}
        </div>
      )}
      <div>
        <h3 className="mb-2 text-[13px] font-semibold">Recent audit</h3>
        {audit.isPending && <p className="text-sm text-ink-2">Loading audit log…</p>}
        {audit.error && <p role="alert" className="text-sm text-danger">{errorMessage(audit.error)}</p>}
        {audit.data && entries.length === 0 && <p className="text-sm text-ink-2">No audit entries yet.</p>}
        {entries.length > 0 && (
          <ul className="divide-y divide-border rounded-xl border border-border bg-panel text-[12px]">
            {entries.map((e, i) => (
              <li key={`${e.time}-${i}`} className="px-3 py-2">
                <span className="font-medium">{e.kind}</span> · {e.target}
                <span className="block text-ink-2">{e.reason} · {new Date(e.time).toLocaleString()}</span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </section>
  )
}
