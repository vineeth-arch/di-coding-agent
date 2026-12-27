import { Button } from '@/components/ui/Button'
import { useIsCloudOnly } from '@/lib/cloudSession'
import { AgentProvidersSettings } from './AgentProvidersSettings'
import { FailoverSettings } from './FailoverSettings'
import { ProviderPolicies } from './ProviderPolicies'

export function ProvidersPage({ onOpenAgents }: { onOpenAgents: () => void }) {
  const cloudOnly = useIsCloudOnly()
  return (
    <div className="flex flex-col gap-6">
      {/* Keys and endpoints live on the machine that runs the backend. */}
      {!cloudOnly && <AgentProvidersSettings />}
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-border bg-panel p-4">
        <p className="text-[12px] text-ink-2">Subscription agents such as Claude Code and Codex sign in under Agents.</p>
        <Button size="sm" variant="soft" onClick={onOpenAgents}>Sign in to agents</Button>
      </div>
      <ProviderPolicies />
      <FailoverSettings />
    </div>
  )
}
