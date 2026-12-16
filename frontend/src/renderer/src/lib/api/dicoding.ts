import { get, post, put } from './client'

export type ProviderView = {
  id: string
  label: string
  kind: 'subscription_cli' | 'local_runtime' | 'api_provider'
  mode: 'subscription' | 'local' | 'paid_api'
  account_identity?: string
  auth_method?: string
  authenticated: boolean
  paid_api: boolean
  paid_api_enabled: boolean
  enabled: boolean
  preferred_order: number
  base_url?: string
  models: Array<{
    id: string
    label: string
    context_length?: number
    supports_tools: boolean
    tool_support_source?: string
    estimated_ram_gb?: number
    recommended_role?: string
    local_inference: boolean
    reasoning_efforts?: string[]
  }>
  default_model?: string
  capabilities: string[]
  tool_compatible: boolean
  health: 'ready' | 'unauthenticated' | 'offline' | 'disabled' | 'error'
  last_refresh?: string
  error?: string
  memory_budget_gb?: number
  concurrency_warning?: string
}

export type QuotaSnapshot = {
  codexbar_available: boolean
  codexbar_version?: string
  thresholds: {
    notice_percent: number
    checkpoint_percent: number
    handoff_percent: number
    refresh_seconds: number
    stale_after_seconds: number
  }
  providers: Array<{
    provider: string
    account_identity?: string
    plan?: string
    session?: {
      label: string
      used_percent?: number
      remaining_percent?: number
      reset_countdown?: string
      reset_description?: string
    }
    weekly?: {
      label: string
      used_percent?: number
      remaining_percent?: number
      reset_countdown?: string
      reset_description?: string
    }
    forecast?: {
      will_last_to_reset: boolean
      summary?: string
      eta_seconds?: number
    }
    local_tokens?: {
      input_tokens: number
      output_tokens: number
      cached_tokens: number
      session_count: number
    }
    estimated_cost_usd?: number
    reset_credits_available?: number
    data_source: string
    provenance: string
    availability: 'available' | 'stale' | 'unknown' | 'error'
    alert: 'ok' | 'notice' | 'checkpoint' | 'handoff' | 'exhausted' | 'unknown'
    last_refresh?: string
    error?: string
  }>
  refreshed_at: string
}

export type FailoverPolicy = {
  mode: string
  subscription_only: boolean
  paid_api_enabled: boolean
  preferred_order: string[]
  max_handoffs_per_run: number
  stopped: boolean
  allowlist: {
    include_objective: boolean
    include_constraints: boolean
    include_messages: boolean
    max_messages: number
    include_git_summary: boolean
    include_decisions_and_tests: boolean
  }
}

export type RegistryEntry = {
  id: string
  name: string
  description?: string
  kind: string
  source_agent: string
  source_path: string
  installed_path?: string
  scope: string
  supported_providers: string[]
  auth_status: string
  health: string
  compatibility: string
  conflicts?: string[]
  enabled: boolean
  imported: boolean
}

export type RegistryBackup = {
  id: string
  created_at: string
  path: string
  item_count: number
  note?: string
}

export type DevStudioOverview = {
  proposals: Array<{
    id: string
    description: string
    agent: string
    status: string
    worktree_path?: string
    worktree_branch?: string
    rollback_ref?: string
    requires_rebuild: boolean
    blocked_reason?: string
    created_at: string
  }>
  roles: Array<{
    id: string
    name: string
    role: string
    instructions: string
    preferred_model: string
    fallback_model: string
    allowed_tools: string[]
    memory_scope: string
    requires_approval: boolean
  }>
  integrations: Array<{
    id: string
    name: string
    method: string
    available: boolean
    detail: string
  }>
  audit_log: Array<{
    timestamp: string
    actor: string
    action: string
    target?: string
    outcome: string
  }>
}

export const fetchDIProviders = () => get<{ providers: ProviderView[] }>('/v1/di/providers')
export const testDIProvider = (id: string) =>
  post<{ id: string; ok: boolean; health: string; latency_ms: number; models_found: number; message: string }>(`/v1/di/providers/${encodeURIComponent(id)}/test`)
export const setDIProviderPolicy = (id: string, body: { enabled: boolean; paid_api_enabled: boolean; preferred_order: number }) =>
  put(`/v1/di/providers/${encodeURIComponent(id)}/policy`, body)

export const fetchDIQuota = (refresh = false) => get<QuotaSnapshot>(`/v1/di/quota?refresh=${refresh ? 'true' : 'false'}`)
export const saveDIQuotaThresholds = (body: QuotaSnapshot['thresholds']) => put('/v1/di/quota/thresholds', body)

export const fetchDIFailoverPolicy = () => get<FailoverPolicy>('/v1/di/failover/policy')
export const saveDIFailoverPolicy = (body: FailoverPolicy) => put<FailoverPolicy>('/v1/di/failover/policy', body)

export const fetchDIRegistry = () => get<{ entries: RegistryEntry[]; backups: RegistryBackup[] }>('/v1/di/registry')
export const importDIRegistry = (entryIds: string[], note = 'Studio import') =>
  post('/v1/di/registry/import', { entry_ids: entryIds, note })
export const rollbackDIRegistry = (backupId: string) =>
  post(`/v1/di/registry/backups/${encodeURIComponent(backupId)}/rollback`)
export const toggleDIRegistryEntry = (id: string, enabled: boolean) =>
  put(`/v1/di/registry/entries/${encodeURIComponent(id)}/toggle`, { enabled })
export const exportDIRulesync = (targets: string[]) =>
  post<{ target_dir: string; files: string[] }>('/v1/di/registry/export-rulesync', { targets })

export const fetchDIDevStudio = () => get<DevStudioOverview>('/v1/di/devstudio')
export const proposeDIImprovement = (body: { description: string; agent?: string; target_paths?: string[]; hot_reload_only?: boolean }) =>
  post('/v1/di/devstudio/propose', body)
export const approveDIProposal = (id: string) => post(`/v1/di/devstudio/proposals/${encodeURIComponent(id)}/approve`)
export const rollbackDIProposal = (id: string) => post(`/v1/di/devstudio/proposals/${encodeURIComponent(id)}/rollback`)
export const stopAllDIAgents = () => post<{ ok: boolean; stopped: number }>('/v1/di/agents/stop-all')
