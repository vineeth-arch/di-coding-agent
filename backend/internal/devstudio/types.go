package devstudio

import "time"

type ProposalStatus string

const (
	StatusDraft            ProposalStatus = "draft"
	StatusActivated        ProposalStatus = "activated"
	StatusRunning          ProposalStatus = "running"
	StatusReady            ProposalStatus = "ready_for_review"
	StatusFailed           ProposalStatus = "failed"
	StatusAwaitingApproval ProposalStatus = "awaiting_approval"
	StatusBlockedSecurity  ProposalStatus = "blocked_security_policy"
	StatusApproved         ProposalStatus = "approved"
	StatusRolledBack       ProposalStatus = "rolled_back"
)

type ImproveRequest struct {
	Description   string   `json:"description"`
	Agent         string   `json:"agent,omitempty"`
	TargetPaths   []string `json:"target_paths,omitempty"`
	HotReloadOnly bool     `json:"hot_reload_only,omitempty"`
}

type ImprovementProposal struct {
	ActivatedRef    string         `json:"activated_ref,omitempty"`
	ThreadID        string         `json:"thread_id,omitempty"`
	RunFinished     bool           `json:"run_finished"`
	FailureReason   string         `json:"failure_reason,omitempty"`
	ReviewedTree    string         `json:"reviewed_tree,omitempty"`
	PreviewPath     string         `json:"preview_path,omitempty"`
	BuildLog        string         `json:"build_log,omitempty"`
	ID              string         `json:"id"`
	Description     string         `json:"description"`
	Agent           string         `json:"agent"`
	Status          ProposalStatus `json:"status"`
	WorktreePath    string         `json:"worktree_path,omitempty"`
	WorktreeBranch  string         `json:"worktree_branch,omitempty"`
	RollbackRef     string         `json:"rollback_ref,omitempty"`
	AffectedModules []string       `json:"affected_modules,omitempty"`
	DiffPreview     string         `json:"diff_preview,omitempty"`
	TestOutput      string         `json:"test_output,omitempty"`
	TestsPassed     bool           `json:"tests_passed"`
	RequiresRebuild bool           `json:"requires_rebuild"`
	BlockedReason   string         `json:"blocked_reason,omitempty"`
	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`
}

type RolePreset struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Role             string   `json:"role"`
	Instructions     string   `json:"instructions"`
	PreferredModel   string   `json:"preferred_model"`
	FallbackModel    string   `json:"fallback_model"`
	AllowedTools     []string `json:"allowed_tools"`
	MemoryScope      string   `json:"memory_scope"`
	RequiresApproval bool     `json:"requires_approval"`
}

type DevIntegrationStatus struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Method    string `json:"method"` // cli|mcp|config
	Available bool   `json:"available"`
	Detail    string `json:"detail"`
}

type AuditEntry struct {
	Timestamp time.Time `json:"timestamp"`
	Actor     string    `json:"actor"`
	Action    string    `json:"action"`
	Target    string    `json:"target,omitempty"`
	Outcome   string    `json:"outcome"`
}
