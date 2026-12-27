import { apiFetch, get, post, put } from './client'
import { readAPIResponse } from './response'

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

export type QuotaWindow = {
  label: string
  used_percent?: number
  remaining_percent?: number
  resets_at?: string
  reset_countdown?: string
  reset_description?: string
  window_minutes?: number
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
    weekly?: QuotaWindow
    extra?: QuotaWindow[]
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
  proactive_handoff?: boolean
  resume_after_reset?: boolean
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
  sources?: string[]
  source_path: string
  installed_path?: string
  runtime_server_id?: string
  application_status?: string
  scope: string
  supported_providers: string[]
  auth_status: string
  health: string
  compatibility: string
  conflicts?: string[]
  enabled: boolean
  imported: boolean
  /** True when Design Insaeit Agent owns this entry, so the toggle changes what agents can use. */
  managed?: boolean
  /** MCP entries only. */
  transport?: 'stdio' | 'http' | 'streamable_http' | 'sse'
}

export type RegistryImportError = {
  entry_id: string
  name: string
  error: string
}

export type RegistryImportResult = {
  backup: RegistryBackup
  imported: RegistryEntry[]
  skipped?: string[]
  errors?: RegistryImportError[]
}

export type ProposalStatus =
  | 'draft'
  | 'awaiting_approval'
  | 'running'
  | 'ready_for_review'
  | 'failed'
  | 'activated'
  | 'rolled_back'
  | 'blocked_security_policy'

export type DevStudioProposal = {
  id: string
  description: string
  agent: string
  status: ProposalStatus
  worktree_path?: string
  worktree_branch?: string
  rollback_ref?: string
  activated_ref?: string
  thread_id?: string
  diff_preview?: string
  test_output?: string
  tests_passed?: boolean
  build_log?: string
  failure_reason?: string
  requires_rebuild: boolean
  blocked_reason?: string
  created_at: string
  updated_at?: string
}

export type ToolOperation = {
  id: string
  tool: string
  command?: string
  status: 'completed' | 'pending' | 'uncertain'
  consequential: boolean
  reconciled?: 'done' | 'not_done'
}

export type HandoffRecord = {
  timestamp: string
  from_provider: string
  from_model?: string
  to_provider: string
  to_model?: string
  reason: string
  checkpoint_id: string
  steps_executed: string[]
}

export type TaskCheckpoint = {
  checkpoint_id: string
  session_id: string
  original_objective: string
  current_provider: string
  current_model?: string
  previous_providers?: string[]
  open_tasks?: string[]
  completed_tasks?: string[]
  files_changed?: string[]
  git_branch?: string
  git_diff_ref?: string
  uncommitted_changes: boolean
  errors?: string[]
  pending_tool_ops?: ToolOperation[]
  next_action?: string
  handoff_history?: HandoffRecord[]
  last_succeeded_at?: string
  created_at: string
}

export type CheckpointSummary = {
  session_id: string
  title: string
  status: string
  current_provider: string
  current_model?: string
  last_handoff?: HandoffRecord
  handoff_count: number
  paused: boolean
  updated_at: string
}

export type RegistryBackup = {
  id: string
  created_at: string
  path: string
  item_count: number
  note?: string
}

export type DevStudioOverview = {
  /** Empty when no source checkout is known; Studio must ask for it. */
  repo_dir: string
  proposals: DevStudioProposal[]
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
export const importDIRegistry = (entryIds: string[], note = 'Studio consolidate') =>
  post<RegistryImportResult>('/v1/di/registry/import', { entry_ids: entryIds, note })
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

// Dev Studio lifecycle
export const collectDIProposal = (id: string) =>
  post<DevStudioProposal>(`/v1/di/devstudio/proposals/${encodeURIComponent(id)}/collect`)
export const activateDIProposal = (id: string) =>
  post<DevStudioProposal>(`/v1/di/devstudio/proposals/${encodeURIComponent(id)}/activate`)
export const setDIDevStudioRepo = (repoDir: string) => put<{ repo_dir: string }>('/v1/di/devstudio/repo', { repo_dir: repoDir })

// Session recovery & handoff history
export const fetchDICheckpoints = () => get<{ checkpoints: CheckpointSummary[] }>('/v1/di/checkpoints')
export const fetchDICheckpoint = (sessionId: string) =>
  get<TaskCheckpoint>(`/v1/di/checkpoints/${encodeURIComponent(sessionId)}`)
export const exportDICheckpointURL = (sessionId: string) => `/v1/di/checkpoints/${encodeURIComponent(sessionId)}/export`
export const resumeDICheckpoint = (sessionId: string) =>
  post<{ ok: boolean }>(`/v1/di/checkpoints/${encodeURIComponent(sessionId)}/resume`)
export const forkDICheckpoint = (sessionId: string) =>
  post<{ session_id: string }>(`/v1/di/checkpoints/${encodeURIComponent(sessionId)}/fork`)
export const reconcileDIToolOp = (sessionId: string, opId: string, outcome: 'done' | 'not_done') =>
  post<TaskCheckpoint>(`/v1/di/checkpoints/${encodeURIComponent(sessionId)}/reconcile`, { op_id: opId, outcome })

// Handoff packet for the next model; works even when no failover checkpoint exists.
export const fetchDIHandoffMarkdown = async (sessionId: string): Promise<string> => {
  const res = await apiFetch(exportDICheckpointURL(sessionId))
  if (!res.ok) await readAPIResponse<never>(res)
  return res.text()
}

// ---- Wave 5: privacy, spend, MCP discovery, project tools ----
export type PrivacyPolicy = { enabled: boolean; updatedAt: string; limitation: string }
export type PrivacyAuditEntry = { time: string; kind: string; target: string; reason: string }
export const fetchDIPrivacy = () => get<PrivacyPolicy>('/v1/di/privacy')
export const setDIPrivacy = (enabled: boolean) => put<PrivacyPolicy>('/v1/di/privacy', { enabled })
export const fetchDIPrivacyAudit = (limit = 50) =>
  get<{ entries: PrivacyAuditEntry[] }>(`/v1/di/privacy/audit?limit=${limit}`)

export type SpendRange = 'today' | '7d' | '30d'
export type SpendCost = {
  usd: number | null
  inr: number | null
  label?: 'estimate' | 'reported' | string
  known: boolean
  partial?: boolean
  unknown_models?: string[]
}
export type SpendSummary = {
  range: string
  rate: { usd_inr: number; as_of?: string; source: string }
  total: SpendCost
  complete: boolean
  unknown_models: string[]
  unknown_tokens: number
  models: Array<{ model_provider: string; model: string; cost: SpendCost }>
  notes: string[]
}
export type SpendLimits = { daily_inr: number; monthly_inr: number; warnings?: string[] }
export type SpendAlertState = 'none' | 'ok' | 'warn' | 'exceeded' | 'unknown'
export type SpendAlert = {
  period: string
  limit_inr: number
  spent_inr: number
  percent: number
  state: SpendAlertState
  label: string
  partial?: boolean
  unknown_models?: string[]
}
export type SpendAlerts = { daily: SpendAlert; monthly: SpendAlert; warnings?: string[] }
export const fetchSpendCost = (range: SpendRange) =>
  get<SpendSummary>(`/v1/usage/cost?range=${encodeURIComponent(range)}`)
export const fetchSpendLimits = () => get<SpendLimits>('/v1/usage/limits')
export const saveSpendLimits = (body: { daily_inr?: number; monthly_inr?: number }) =>
  put<SpendLimits>('/v1/usage/limits', body)
export const fetchSpendAlerts = () => get<SpendAlerts>('/v1/usage/alerts')

export type RemoteMCPServer = {
  name: string
  description?: string
  version: string
  repository_url?: string
  is_remote: boolean
  is_local: boolean
}
export type MCPRecommendation = {
  id: string
  name: string
  category: string
  reason: string
  evidence: string[]
  transport: string
  permissions: string
  already_installed: boolean
  overlaps_with?: string
  registry?: RemoteMCPServer
}
export type MCPHealthReport = {
  ok: boolean
  latency_ms: number
  tool_count: number
  tool_names?: string[]
  error_class?: string
  error?: string
}
// The backend reads the query as `search` (not `q`).
export const searchRemoteMCP = (query: string) =>
  get<{ servers: RemoteMCPServer[] | null; next_cursor?: string }>(
    `/v1/di/registry/remote/servers?search=${encodeURIComponent(query)}`,
  )
export const fetchMCPRecommendations = (projectId: string) =>
  get<{ recommendations: MCPRecommendation[] | null }>(
    `/v1/di/registry/recommendations?project=${encodeURIComponent(projectId)}&resolve=1`,
  )
export const checkMCPHealth = (id: string) =>
  post<MCPHealthReport>(`/v1/di/registry/mcp/${encodeURIComponent(id)}/health`)

export type ProjectDecision = {
  id: string
  title: string
  rationale: string
  status: 'proposed' | 'approved' | 'superseded' | string
  approved_by?: string
  files: string[] | null
  created_at: string
}
export type QASuite = { kind: string; status: string; reason?: string; command?: string[] }
export type QASuiteResult = {
  kind: string
  status: string
  error?: string
  duration_ms: number
  passed: number
  failed: number
  skipped: number
}
export type QARunResult = {
  suites: QASuite[]
  result: { suites: QASuiteResult[]; duration_ms: number }
  markdown: string
}
export type DesignToken = { name: string; value: string; file: string; line: number; selector: string }
export type DesignTokenUpdate = {
  file: string
  name: string
  selector: string
  line: number
  oldValue: string
  newValue: string
}
const projectDI = (id: string, rest: string) => `/v1/di/projects/${encodeURIComponent(id)}${rest}`
export const fetchProjectDecisions = (id: string) =>
  get<{ decisions: ProjectDecision[] | null }>(projectDI(id, '/decisions'))
export const approveProjectDecision = (id: string, decisionId: string) =>
  post<ProjectDecision>(projectDI(id, `/decisions/${encodeURIComponent(decisionId)}/approve`))
export const fetchQASuites = (id: string) => get<{ suites: QASuite[] | null }>(projectDI(id, '/qa/suites'))
export const runQA = (id: string) => post<QARunResult>(projectDI(id, '/qa/run'), {})
export const fetchDesignTokens = (id: string) =>
  get<{ tokens: DesignToken[]; truncated: boolean }>(projectDI(id, '/design/tokens'))
export const updateDesignToken = (id: string, body: DesignTokenUpdate) =>
  put<{ diff: string }>(projectDI(id, '/design/tokens'), body)

// Prompt for an independent debugging agent, built from a QA run's markdown evidence.
export const fetchQADebugPrompt = (id: string, markdown: string) =>
  post<{ prompt: string }>(projectDI(id, '/qa/debug-prompt'), { markdown })
