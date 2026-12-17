package quota

import "time"

type DataProvenance string

const (
	ProvenanceSubscriptionLive DataProvenance = "subscription_live"
	ProvenanceLocalCounted     DataProvenance = "local_counted"
	ProvenanceCostEstimate     DataProvenance = "cost_estimate"
	ProvenanceUnknown          DataProvenance = "unknown"
)

type AvailabilityStatus string

const (
	StatusAvailable AvailabilityStatus = "available"
	StatusStale     AvailabilityStatus = "stale"
	StatusUnknown   AvailabilityStatus = "unknown"
	StatusError     AvailabilityStatus = "error"
)

type AlertLevel string

const (
	AlertOK         AlertLevel = "ok"
	AlertNotice     AlertLevel = "notice"
	AlertCheckpoint AlertLevel = "checkpoint"
	AlertHandoff    AlertLevel = "handoff"
	AlertExhausted  AlertLevel = "exhausted"
	AlertUnknown    AlertLevel = "unknown"
)

type ThresholdConfig struct {
	NoticePercent     float64 `json:"notice_percent"`
	CheckpointPercent float64 `json:"checkpoint_percent"`
	HandoffPercent    float64 `json:"handoff_percent"`
	RefreshSeconds    int     `json:"refresh_seconds"`
	StaleAfterSeconds int     `json:"stale_after_seconds"`
}

func DefaultThresholds() ThresholdConfig {
	return ThresholdConfig{
		NoticePercent:     25,
		CheckpointPercent: 15,
		HandoffPercent:    10,
		RefreshSeconds:    60,
		StaleAfterSeconds: 300,
	}
}

type WindowQuota struct {
	Label            string     `json:"label"`
	UsedPercent      *float64   `json:"used_percent,omitempty"`
	RemainingPercent *float64   `json:"remaining_percent,omitempty"`
	ResetsAt         *time.Time `json:"resets_at,omitempty"`
	ResetCountdown   string     `json:"reset_countdown,omitempty"`
	ResetDescription string     `json:"reset_description,omitempty"`
	WindowMinutes    int        `json:"window_minutes,omitempty"`
}

type Forecast struct {
	DeltaPercent        float64 `json:"delta_percent,omitempty"`
	WillLastToReset     bool    `json:"will_last_to_reset"`
	Stage               string  `json:"stage,omitempty"`
	ExpectedUsedPercent float64 `json:"expected_used_percent,omitempty"`
	Summary             string  `json:"summary,omitempty"`
	ETASeconds          int64   `json:"eta_seconds,omitempty"`
}

type LocalTokenUsage struct {
	InputTokens  int64 `json:"input_tokens"`
	OutputTokens int64 `json:"output_tokens"`
	CachedTokens int64 `json:"cached_tokens"`
	SessionCount int   `json:"session_count"`
}

type ProviderQuota struct {
	Provider        string             `json:"provider"`
	AccountIdentity string             `json:"account_identity,omitempty"`
	Plan            string             `json:"plan,omitempty"`
	Session         *WindowQuota       `json:"session,omitempty"`
	Weekly          *WindowQuota       `json:"weekly,omitempty"`
	Tertiary        *WindowQuota       `json:"tertiary,omitempty"`
	Extra           []WindowQuota      `json:"extra,omitempty"`
	Forecast        *Forecast          `json:"forecast,omitempty"`
	LocalTokens     *LocalTokenUsage   `json:"local_tokens,omitempty"`
	EstimatedCost   *float64           `json:"estimated_cost_usd,omitempty"`
	ResetCredits    int                `json:"reset_credits_available,omitempty"`
	DataSource      string             `json:"data_source"`
	Provenance      DataProvenance     `json:"provenance"`
	Availability    AvailabilityStatus `json:"availability"`
	Alert           AlertLevel         `json:"alert"`
	DataConfidence  string             `json:"data_confidence,omitempty"`
	LastRefresh     *time.Time         `json:"last_refresh,omitempty"`
	Error           string             `json:"error,omitempty"`
}

type HistoryEntry struct {
	CapturedAt       time.Time  `json:"captured_at"`
	Provider         string     `json:"provider"`
	SessionRemaining *float64   `json:"session_remaining,omitempty"`
	WeeklyRemaining  *float64   `json:"weekly_remaining,omitempty"`
	Alert            AlertLevel `json:"alert"`
	Provenance       string     `json:"provenance"`
}

type DashboardSnapshot struct {
	CodexBarAvailable bool            `json:"codexbar_available"`
	CodexBarVersion   string          `json:"codexbar_version,omitempty"`
	Thresholds        ThresholdConfig `json:"thresholds"`
	Providers         []ProviderQuota `json:"providers"`
	History           []HistoryEntry  `json:"history"`
	RefreshedAt       time.Time       `json:"refreshed_at"`
}
