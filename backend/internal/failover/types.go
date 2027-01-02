package failover

import "time"

type RoutingMode string

const (
	ModeManual           RoutingMode = "manual"
	ModeSuggestFallback  RoutingMode = "suggest_fallback"
	ModeAutoSafeFallback RoutingMode = "auto_safe_fallback"
	ModePreferredOrder   RoutingMode = "preferred_order"
	ModeHighestQuota     RoutingMode = "highest_quota"
	ModeLocalOnly        RoutingMode = "local_only"
	ModeSubscriptionOnly RoutingMode = "subscription_only"
	ModeTaskBased        RoutingMode = "task_based"
)

type FailureCategory string

const (
	FailureQuotaExhausted   FailureCategory = "quota_exhausted"
	FailureRateLimited      FailureCategory = "rate_limited"
	FailureUsageWindowReset FailureCategory = "usage_window_reset"
	FailureAuthError        FailureCategory = "auth_error"
	FailureTemporaryOutage  FailureCategory = "temporary_outage"
	FailureContextExhausted FailureCategory = "context_window_exhausted"
	FailureToolMismatch     FailureCategory = "tool_capability_mismatch"
	FailureNetworkFailure   FailureCategory = "network_failure"
	FailureUnknown          FailureCategory = "unknown"
)

type FailureClassification struct {
	Category         FailureCategory `json:"category"`
	EligibleFallback bool            `json:"eligible_fallback"`
	RetrySameAllowed bool            `json:"retry_same_allowed"`
	Reason           string          `json:"reason"`
}

type ToolOperation struct {
	ID            string `json:"id"`
	Tool          string `json:"tool"`
	Command       string `json:"command,omitempty"`
	Status        string `json:"status"` // completed|pending|uncertain
	Consequential bool   `json:"consequential"`
	// Reconciled records the user's answer for an uncertain op: done|not_done.
	Reconciled string `json:"reconciled,omitempty"`
}

type HandoffRecord struct {
	Timestamp     time.Time       `json:"timestamp"`
	FromProvider  string          `json:"from_provider"`
	FromModel     string          `json:"from_model,omitempty"`
	ToProvider    string          `json:"to_provider"`
	ToModel       string          `json:"to_model,omitempty"`
	Reason        FailureCategory `json:"reason"`
	CheckpointID  string          `json:"checkpoint_id"`
	PausedForSync bool            `json:"paused_for_reconcile,omitempty"`
	StepsExecuted []string        `json:"steps_executed"`
}

type ConversationMessage struct {
	Role      string `json:"role"`
	Content   string `json:"content"`
	Provider  string `json:"provider,omitempty"`
	Timestamp string `json:"timestamp,omitempty"`
}

type PortableControls struct {
	SourceAuthority     string `json:"source_authority"`
	TargetAuthorization string `json:"target_authorization"`
	Attachments         string `json:"attachments"`
}

type WorkspaceEvidence struct {
	ProjectDir string `json:"project_dir,omitempty"`
	GitBranch  string `json:"git_branch,omitempty"`
	GitHead    string `json:"git_head,omitempty"`
	Dirty      bool   `json:"dirty"`
	Decision   string `json:"decision"`
	Reason     string `json:"reason"`
}

type TaskCheckpoint struct {
	CheckpointID         string                `json:"checkpoint_id"`
	SessionID            string                `json:"session_id"`
	ProjectID            string                `json:"project_id,omitempty"`
	OriginalObjective    string                `json:"original_objective"`
	Constraints          []string              `json:"constraints,omitempty"`
	AcceptanceCriteria   []string              `json:"acceptance_criteria,omitempty"`
	ConversationMessages []ConversationMessage `json:"conversation_messages,omitempty"`
	Attachments          []string              `json:"attachments,omitempty"`
	CurrentProvider      string                `json:"current_provider"`
	CurrentModel         string                `json:"current_model,omitempty"`
	PreviousProviders    []string              `json:"previous_providers,omitempty"`
	OpenTasks            []string              `json:"open_tasks,omitempty"`
	CompletedTasks       []string              `json:"completed_tasks,omitempty"`
	TechnicalDecisions   []string              `json:"technical_decisions,omitempty"`
	FilesChanged         []string              `json:"files_changed,omitempty"`
	GitBranch            string                `json:"git_branch,omitempty"`
	GitWorktree          string                `json:"git_worktree,omitempty"`
	GitDiffRef           string                `json:"git_diff_ref,omitempty"`
	UncommittedChanges   bool                  `json:"uncommitted_changes"`
	TestCommands         []string              `json:"test_commands,omitempty"`
	TestResults          string                `json:"test_results,omitempty"`
	Errors               []string              `json:"errors,omitempty"`
	PendingApprovals     []string              `json:"pending_approvals,omitempty"`
	PendingToolOps       []ToolOperation       `json:"pending_tool_ops,omitempty"`
	WorkflowPosition     string                `json:"workflow_position,omitempty"`
	LastSafeCheckpoint   string                `json:"last_safe_checkpoint,omitempty"`
	NextAction           string                `json:"next_action,omitempty"`
	PermissionScope      string                `json:"permission_scope,omitempty"`
	Controls             PortableControls      `json:"controls,omitempty"`
	Workspace            *WorkspaceEvidence    `json:"workspace,omitempty"`
	HandoffHistory       []HandoffRecord       `json:"handoff_history,omitempty"`
	LastSucceededAt      time.Time             `json:"last_succeeded_at,omitzero"`
	CreatedAt            time.Time             `json:"created_at"`
}

type DataBoundaryAllowlist struct {
	IncludeObjective        bool `json:"include_objective"`
	IncludeConstraints      bool `json:"include_constraints"`
	IncludeMessages         bool `json:"include_messages"`
	MaxMessages             int  `json:"max_messages"`
	IncludeGitSummary       bool `json:"include_git_summary"`
	IncludeDecisionsAndTest bool `json:"include_decisions_and_tests"`
}

func DefaultAllowlist() DataBoundaryAllowlist {
	return DataBoundaryAllowlist{
		IncludeObjective:        true,
		IncludeConstraints:      true,
		IncludeMessages:         true,
		MaxMessages:             20,
		IncludeGitSummary:       true,
		IncludeDecisionsAndTest: true,
	}
}

type RoutingPolicy struct {
	Mode              RoutingMode       `json:"mode"`
	SubscriptionOnly  bool              `json:"subscription_only"`
	PaidAPIEnabled    bool              `json:"paid_api_enabled"`
	PreferredOrder    []string          `json:"preferred_order"`
	TaskPreferences   map[string]string `json:"task_preferences,omitempty"`
	MaxHandoffsPerRun int               `json:"max_handoffs_per_run"`
	Stopped           bool              `json:"stopped"`
	// ProactiveHandoff switches provider after a turn ends once the thread's
	// plan limit reaches the handoff level, before it runs out mid-task. Off
	// by default: it changes agents without a failure.
	ProactiveHandoff bool `json:"proactive_handoff"`
	// ResumeAfterReset continues a thread once the limit that stopped it resets.
	ResumeAfterReset bool                  `json:"resume_after_reset"`
	Allowlist        DataBoundaryAllowlist `json:"allowlist"`
}

func DefaultPolicy() RoutingPolicy {
	return RoutingPolicy{
		Mode:              ModeAutoSafeFallback,
		SubscriptionOnly:  true,
		PaidAPIEnabled:    false,
		PreferredOrder:    []string{"codex", "claude", "antigravity", "grok", "opencode", "ollama", "lmstudio"},
		MaxHandoffsPerRun: 3,
		ResumeAfterReset:  true,
		Allowlist:         DefaultAllowlist(),
	}
}

type ModelChoice struct {
	Agent           string
	Model           string
	ModelProvider   string
	ReasoningEffort string
	StrictModel     bool
}

type HandoffRequest struct {
	SessionID           string          `json:"session_id"`
	ProjectDir          string          `json:"project_dir"`
	TaskType            string          `json:"task_type,omitempty"`
	TargetProvider      string          `json:"target_provider,omitempty"`
	TargetModel         string          `json:"target_model,omitempty"`
	TargetModelProvider string          `json:"target_model_provider,omitempty"`
	TargetEffort        string          `json:"target_effort,omitempty"`
	TriggerError        string          `json:"trigger_error,omitempty"`
	TriggerStatus       int             `json:"trigger_status,omitempty"`
	AIRCategory         string          `json:"air_category,omitempty"`
	RequiredTools       []string        `json:"required_tools,omitempty"`
	Checkpoint          TaskCheckpoint  `json:"checkpoint"`
	ActiveToolOps       []ToolOperation `json:"active_tool_ops,omitempty"`
	ManualOverride      bool            `json:"manual_override,omitempty"`
	// TurnEnded marks a handoff that follows a finished turn: anything running
	// by now is newer and must not be cancelled.
	TurnEnded bool `json:"-"`
}

type HandoffResult struct {
	OK                   bool                  `json:"ok"`
	SuggestedOnly        bool                  `json:"suggested_only,omitempty"`
	PausedForReconcile   bool                  `json:"paused_for_reconcile,omitempty"`
	ReconcileReason      string                `json:"reconcile_reason,omitempty"`
	Classification       FailureClassification `json:"classification"`
	SelectedProvider     string                `json:"selected_provider,omitempty"`
	SelectedModel        string                `json:"selected_model,omitempty"`
	Checkpoint           TaskCheckpoint        `json:"checkpoint"`
	BoundedContextPrompt string                `json:"bounded_context_prompt,omitempty"`
	Record               *HandoffRecord        `json:"record,omitempty"`
	AllExhaustedAdvice   string                `json:"all_exhausted_advice,omitempty"`
}
