package providershub

import "time"

type ProviderKind string

const (
	KindSubscriptionCLI ProviderKind = "subscription_cli"
	KindLocalRuntime    ProviderKind = "local_runtime"
	KindAPIProvider     ProviderKind = "api_provider"
)

type AuthMode string

const (
	ModeSubscription AuthMode = "subscription"
	ModeLocal        AuthMode = "local"
	ModePaidAPI      AuthMode = "paid_api"
)

type HealthState string

const (
	HealthReady           HealthState = "ready"
	HealthUnauthenticated HealthState = "unauthenticated"
	HealthOffline         HealthState = "offline"
	HealthDisabled        HealthState = "disabled"
	HealthError           HealthState = "error"
)

type ModelDescriptor struct {
	ID                string   `json:"id"`
	Label             string   `json:"label"`
	ContextLength     int      `json:"context_length,omitempty"`
	SupportsTools     bool     `json:"supports_tools"`
	ToolSupportSource string   `json:"tool_support_source,omitempty"`
	EstimatedRAMGB    float64  `json:"estimated_ram_gb,omitempty"`
	RecommendedRole   string   `json:"recommended_role,omitempty"`
	LocalInference    bool     `json:"local_inference"`
	ReasoningEfforts  []string `json:"reasoning_efforts,omitempty"`
}

type ProviderPolicy struct {
	ID             string `json:"id"`
	Enabled        bool   `json:"enabled"`
	PaidAPIEnabled bool   `json:"paid_api_enabled"`
	PreferredOrder int    `json:"preferred_order"`
}

type ProviderView struct {
	ID                 string            `json:"id"`
	Label              string            `json:"label"`
	Kind               ProviderKind      `json:"kind"`
	Mode               AuthMode          `json:"mode"`
	AccountIdentity    string            `json:"account_identity,omitempty"`
	AuthMethod         string            `json:"auth_method,omitempty"`
	Authenticated      bool              `json:"authenticated"`
	PaidAPI            bool              `json:"paid_api"`
	PaidAPIEnabled     bool              `json:"paid_api_enabled"`
	Enabled            bool              `json:"enabled"`
	PreferredOrder     int               `json:"preferred_order"`
	BaseURL            string            `json:"base_url,omitempty"`
	Models             []ModelDescriptor `json:"models"`
	DefaultModel       string            `json:"default_model,omitempty"`
	Capabilities       []string          `json:"capabilities"`
	ToolCompatible     bool              `json:"tool_compatible"`
	Health             HealthState       `json:"health"`
	LastRefresh        *time.Time        `json:"last_refresh,omitempty"`
	Error              string            `json:"error,omitempty"`
	MemoryBudgetGB     int               `json:"memory_budget_gb,omitempty"`
	ConcurrencyWarning string            `json:"concurrency_warning,omitempty"`
}

type ConnectionTestResult struct {
	ID          string      `json:"id"`
	OK          bool        `json:"ok"`
	Health      HealthState `json:"health"`
	LatencyMS   int64       `json:"latency_ms"`
	ModelsFound int         `json:"models_found"`
	Message     string      `json:"message"`
	TestedAt    time.Time   `json:"tested_at"`
}
