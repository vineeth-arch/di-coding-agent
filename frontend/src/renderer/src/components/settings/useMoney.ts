import { useQuery } from '@tanstack/react-query'
import { formatINR } from '@/components/studio/panelUtils'
import { fetchSpendCost } from '@/lib/api/dicoding'
import { formatUsd } from '@/lib/usageCost'

// Costs arrive in dollars; show them in rupees at the backend's current rate.
export function useMoney(): (usd: number) => string {
  const rate = useQuery({ queryKey: ['di-spend', 'today'], queryFn: () => fetchSpendCost('today') }).data?.rate.usd_inr
  return (usd) => (rate ? formatINR(usd * rate) : formatUsd(usd))
}
