import { SpendPanel } from '@/components/studio/SpendPanel'
import { PlanLimits } from './PlanLimits'
import { UsageSettings } from './UsageSettings'

// Everything about consumption in one place: tokens, plan limits, spend.
export function UsagePage() {
  return (
    <div className="flex flex-col gap-6">
      <UsageSettings />
      <PlanLimits />
      <SpendPanel />
    </div>
  )
}
