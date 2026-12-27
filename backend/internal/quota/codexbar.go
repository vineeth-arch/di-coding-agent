package quota

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

type Runner interface {
	Available() (string, bool)
	UsageJSON(ctx context.Context, provider string) ([]byte, error)
	CostJSON(ctx context.Context, provider string) ([]byte, error)
	GuardJSON(ctx context.Context, provider string, minRemaining float64) ([]byte, error)
}

type CLIRunner struct {
	Binary string
}

func NewCLIRunner() CLIRunner {
	return CLIRunner{Binary: "codexbar"}
}

func (r CLIRunner) path() (string, error) {
	bin := strings.TrimSpace(r.Binary)
	if bin == "" {
		bin = "codexbar"
	}
	if p, err := exec.LookPath(bin); err == nil {
		return p, nil
	}
	if bin == "codexbar" {
		for _, candidate := range []string{"/opt/homebrew/bin/codexbar", "/usr/local/bin/codexbar"} {
			if info, err := exec.LookPath(candidate); err == nil {
				return info, nil
			}
		}
	}
	return "", exec.ErrNotFound
}

// command stops waiting on codexbar's pipes a second after it exits or is
// killed, so a child that inherited them cannot hang the caller.
func command(ctx context.Context, path string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.WaitDelay = time.Second
	return cmd
}

func (r CLIRunner) Available() (string, bool) {
	p, err := r.path()
	if err != nil {
		return "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := command(ctx, p, "--version").CombinedOutput()
	if err != nil {
		return "", true
	}
	return strings.TrimSpace(string(out)), true
}

func (r CLIRunner) UsageJSON(ctx context.Context, provider string) ([]byte, error) {
	return r.run(ctx, "usage", "--format", "json", "--provider", normalizeProviderArg(provider))
}

func (r CLIRunner) CostJSON(ctx context.Context, provider string) ([]byte, error) {
	return r.run(ctx, "cost", "--format", "json", "--provider", normalizeProviderArg(provider))
}

func (r CLIRunner) GuardJSON(ctx context.Context, provider string, minRemaining float64) ([]byte, error) {
	return r.run(ctx, "guard", "--provider", normalizeProviderArg(provider), "--min-remaining", fmt.Sprintf("%.0f", minRemaining), "--json")
}

func (r CLIRunner) run(ctx context.Context, args ...string) ([]byte, error) {
	p, err := r.path()
	if err != nil {
		return nil, err
	}
	cmd := command(ctx, p, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	if stdout.Len() > 0 {
		return bytes.TrimSpace(stdout.Bytes()), nil
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, errors.New(msg)
	}
	return nil, nil
}

func normalizeProviderArg(provider string) string {
	p := strings.ToLower(strings.TrimSpace(provider))
	if p == "" {
		return "all"
	}
	return p
}

type codexBarUsageItem struct {
	Provider string `json:"provider"`
	Source   string `json:"source"`
	Version  string `json:"version"`
	Error    *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
	Pace *struct {
		Secondary *codexBarPace `json:"secondary,omitempty"`
		Primary   *codexBarPace `json:"primary,omitempty"`
	} `json:"pace,omitempty"`
	ResetCredits *struct {
		Available int `json:"available"`
	} `json:"resetCredits,omitempty"`
	Usage *struct {
		AccountEmail   string          `json:"accountEmail"`
		LoginMethod    string          `json:"loginMethod"`
		UpdatedAt      string          `json:"updatedAt"`
		DataConfidence string          `json:"dataConfidence"`
		Primary        *codexBarWindow `json:"primary,omitempty"`
		Secondary      *codexBarWindow `json:"secondary,omitempty"`
		Tertiary       *codexBarWindow `json:"tertiary,omitempty"`
		ExtraWindows   []struct {
			Title  string          `json:"title"`
			Window *codexBarWindow `json:"window"`
		} `json:"extraRateWindows,omitempty"`
		ProviderCost   *struct {
			Used float64 `json:"used"`
		} `json:"providerCost,omitempty"`
		Identity *struct {
			AccountEmail string `json:"accountEmail"`
			LoginMethod  string `json:"loginMethod"`
		} `json:"identity,omitempty"`
	} `json:"usage,omitempty"`
	RateWindowLabels *struct {
		Primary   string `json:"primary"`
		Secondary string `json:"secondary"`
		Tertiary  string `json:"tertiary"`
	} `json:"rateWindowLabels,omitempty"`
}

type codexBarPace struct {
	DeltaPercent        float64 `json:"deltaPercent"`
	WillLastToReset     bool    `json:"willLastToReset"`
	Stage               string  `json:"stage"`
	ExpectedUsedPercent float64 `json:"expectedUsedPercent"`
	Summary             string  `json:"summary"`
	ETASeconds          int64   `json:"etaSeconds"`
}

type codexBarWindow struct {
	UsedPercent      *float64 `json:"usedPercent"`
	ResetsAt         string   `json:"resetsAt"`
	WindowMinutes    int      `json:"windowMinutes"`
	ResetDescription string   `json:"resetDescription"`
}

type codexBarCostItem struct {
	Provider string   `json:"provider"`
	TotalUSD *float64 `json:"totalCostUSD"`
	CostUSD  *float64 `json:"costUSD"`
}

func parseUsagePayload(raw []byte, now time.Time, thresholds ThresholdConfig) ([]ProviderQuota, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, nil
	}
	var items []codexBarUsageItem
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &items); err != nil {
			return nil, err
		}
	} else {
		var single codexBarUsageItem
		if err := json.Unmarshal(trimmed, &single); err != nil {
			return nil, err
		}
		items = []codexBarUsageItem{single}
	}

	out := make([]ProviderQuota, 0, len(items))
	for _, item := range items {
		pq := ProviderQuota{
			Provider:     strings.ToLower(strings.TrimSpace(item.Provider)),
			DataSource:   firstString(item.Source, "codexbar"),
			Provenance:   ProvenanceSubscriptionLive,
			Availability: StatusUnknown,
			Alert:        AlertUnknown,
		}
		if item.Error != nil && strings.TrimSpace(item.Error.Message) != "" {
			pq.Availability = StatusError
			pq.Error = strings.TrimSpace(item.Error.Message)
		}
		if item.ResetCredits != nil {
			pq.ResetCredits = item.ResetCredits.Available
		}
		if item.Pace != nil {
			pace := item.Pace.Secondary
			if pace == nil {
				pace = item.Pace.Primary
			}
			if pace != nil {
				pq.Forecast = &Forecast{
					DeltaPercent:        pace.DeltaPercent,
					WillLastToReset:     pace.WillLastToReset,
					Stage:               pace.Stage,
					ExpectedUsedPercent: pace.ExpectedUsedPercent,
					Summary:             pace.Summary,
					ETASeconds:          pace.ETASeconds,
				}
			}
		}
		if item.Usage != nil {
			pq.DataConfidence = item.Usage.DataConfidence
			pq.AccountIdentity = firstString(item.Usage.AccountEmail)
			pq.Plan = firstString(item.Usage.LoginMethod)
			if item.Usage.Identity != nil {
				if pq.AccountIdentity == "" {
					pq.AccountIdentity = item.Usage.Identity.AccountEmail
				}
				if pq.Plan == "" {
					pq.Plan = item.Usage.Identity.LoginMethod
				}
			}
			if ts, err := time.Parse(time.RFC3339, item.Usage.UpdatedAt); err == nil {
				pq.LastRefresh = &ts
				if now.Sub(ts) > time.Duration(thresholds.StaleAfterSeconds)*time.Second {
					pq.Availability = StatusStale
				} else if pq.Error == "" {
					pq.Availability = StatusAvailable
				}
			}
			primaryLabel := "Session"
			secondaryLabel := "Weekly"
			tertiaryLabel := "Tertiary"
			if item.RateWindowLabels != nil {
				primaryLabel = firstString(item.RateWindowLabels.Primary, primaryLabel)
				secondaryLabel = firstString(item.RateWindowLabels.Secondary, secondaryLabel)
				tertiaryLabel = firstString(item.RateWindowLabels.Tertiary, tertiaryLabel)
			}
			pq.Session = convertWindow(primaryLabel, item.Usage.Primary, now)
			pq.Weekly = convertWindow(secondaryLabel, item.Usage.Secondary, now)
			pq.Tertiary = convertWindow(tertiaryLabel, item.Usage.Tertiary, now)
			// Per-model caps such as Claude "Fable only"; rows without a window length are status text.
			for _, ex := range item.Usage.ExtraWindows {
				if ex.Window == nil || ex.Window.WindowMinutes == 0 || strings.TrimSpace(ex.Title) == "" {
					continue
				}
				if w := convertWindow(strings.TrimSpace(ex.Title), ex.Window, now); w != nil {
					pq.Extra = append(pq.Extra, *w)
				}
			}
			if item.Usage.ProviderCost != nil && item.Usage.ProviderCost.Used > 0 {
				v := item.Usage.ProviderCost.Used
				pq.EstimatedCost = &v
			}
			if pq.Availability == StatusUnknown && (pq.Session != nil || pq.Weekly != nil) {
				pq.Availability = StatusAvailable
			}
		}
		if pq.Availability == StatusUnknown && pq.Error == "" {
			pq.Provenance = ProvenanceUnknown
		}
		pq.Alert = evaluateAlert(pq.Session, pq.Weekly, thresholds)
		out = append(out, pq)
	}
	return out, nil
}

func convertWindow(label string, w *codexBarWindow, now time.Time) *WindowQuota {
	if w == nil {
		return nil
	}
	out := &WindowQuota{
		Label:            label,
		WindowMinutes:    w.WindowMinutes,
		ResetDescription: w.ResetDescription,
	}
	if w.UsedPercent != nil {
		used := clampPercent(*w.UsedPercent)
		rem := clampPercent(100 - used)
		out.UsedPercent = &used
		out.RemainingPercent = &rem
	}
	if ts, err := time.Parse(time.RFC3339, w.ResetsAt); err == nil {
		out.ResetsAt = &ts
		out.ResetCountdown = formatCountdown(ts.Sub(now))
	}
	return out
}

func clampPercent(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func formatCountdown(d time.Duration) string {
	if d <= 0 {
		return "now"
	}
	hours := int(d.Hours())
	mins := int(d.Minutes()) % 60
	if hours >= 24 {
		days := hours / 24
		remH := hours % 24
		return fmt.Sprintf("%dd %dh", days, remH)
	}
	if hours > 0 {
		return fmt.Sprintf("%dh %dm", hours, mins)
	}
	return fmt.Sprintf("%dm", max(1, mins))
}

func firstString(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
