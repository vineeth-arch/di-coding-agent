// Automatic switching tries `order` first, then the rest as listed.
export function orderedProviders<T extends { id: string }>(providers: T[], order: string[]): T[] {
  const rank = (id: string) => (order.includes(id) ? order.indexOf(id) : order.length)
  return [...providers].sort((a, b) => rank(a.id) - rank(b.id))
}

// The order to save after moving one provider a step; null when it cannot move.
export function movedOrder(providers: Array<{ id: string }>, order: string[], id: string, step: 1 | -1): string[] | null {
  const shown = orderedProviders(providers, order).map((p) => p.id)
  const other = shown[shown.indexOf(id) + step]
  if (!other) return null
  const full = [...new Set([...order, ...shown])]
  return full.map((entry) => (entry === id ? other : entry === other ? id : entry))
}

// preferred_order and subscription_only route the same as the default in the
// app, and task_based needs a task type only API callers send; each is offered
// only when already saved, task_based also with advanced pages on.
const ROUTING_MODES = [
  { id: 'manual', label: 'Manual: never switch automatically' },
  { id: 'suggest_fallback', label: 'Suggest a fallback, do not switch' },
  { id: 'auto_safe_fallback', label: 'Switch automatically, in the order below' },
  { id: 'preferred_order', label: 'Preferred order (same as automatic)', extra: true },
  { id: 'highest_quota', label: 'Switch to the most remaining quota' },
  { id: 'local_only', label: 'Switch to local models only' },
  { id: 'subscription_only', label: 'Subscriptions and local only', extra: true },
  { id: 'task_based', label: 'Task-based (only for API handoffs that name a task type)', extra: true },
]

export function routingModes(saved: string, advanced: boolean) {
  return ROUTING_MODES.filter((m) => !m.extra || m.id === saved || (advanced && m.id === 'task_based'))
}
