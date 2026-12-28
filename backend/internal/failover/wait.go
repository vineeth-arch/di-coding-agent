package failover

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gluonfield/jaz/backend/internal/quota"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

const (
	waitPrefix   = "limit_wait_"
	maxResetWait = 8 * 24 * time.Hour
)

// LimitWait is a thread that continues by itself once a usage limit resets, or
// shortly after its provider could not be reached.
type LimitWait struct {
	SessionID     string    `json:"session_id"`
	TurnID        string    `json:"turn_id"`
	TurnStartedAt time.Time `json:"turn_started_at"`
	Agent         string    `json:"agent"`
	Model         string    `json:"model,omitempty"`
	ModelProvider string    `json:"model_provider,omitempty"`
	ResumeAt      time.Time `json:"resume_at"`
	Reschedules   int       `json:"reschedules,omitempty"`
	// Retry numbers a network retry; zero is a wait for a limit reset.
	Retry int `json:"retry,omitempty"`
}

// SetClock replaces the wall clock, for tests.
func (s *Service) SetClock(now func() time.Time) { s.now = now }

func (s *Service) Now() time.Time { return s.now() }

func (s *Service) SaveWait(w LimitWait) error {
	s.waitMu.Lock()
	defer s.waitMu.Unlock()
	return s.saveWait(w)
}

func (s *Service) saveWait(w LimitWait) error {
	raw, err := json.Marshal(w)
	if err != nil {
		return err
	}
	_, err = s.store.SaveSetting(settingsNamespace, waitPrefix+w.SessionID, raw)
	return err
}

func (s *Service) Wait(sessionID string) (LimitWait, bool) {
	var w LimitWait
	setting, err := s.store.LoadSetting(settingsNamespace, waitPrefix+sessionID)
	if err != nil || json.Unmarshal(setting.Value, &w) != nil {
		return LimitWait{}, false
	}
	return w, true
}

func (s *Service) Waits() ([]LimitWait, error) {
	settings, err := s.store.ListSettings(settingsNamespace)
	if err != nil {
		return nil, err
	}
	var waits []LimitWait
	for _, setting := range settings {
		var w LimitWait
		if strings.HasPrefix(setting.Key, waitPrefix) && json.Unmarshal(setting.Value, &w) == nil {
			waits = append(waits, w)
		}
	}
	return waits, nil
}

func (s *Service) DropWait(sessionID string) error {
	s.waitMu.Lock()
	defer s.waitMu.Unlock()
	err := s.store.DeleteSetting(settingsNamespace, waitPrefix+sessionID)
	if errors.Is(err, storage.ErrSettingNotFound) {
		return nil
	}
	return err
}

// TakeWait removes w and reports whether this call was the one that did, so
// only one caller ever acts on it.
func (s *Service) TakeWait(w LimitWait) bool {
	s.waitMu.Lock()
	defer s.waitMu.Unlock()
	return s.holds(w) && s.store.DeleteSetting(settingsNamespace, waitPrefix+w.SessionID) == nil
}

// MoveWait replaces old with next unless old was removed or changed meanwhile.
func (s *Service) MoveWait(old, next LimitWait) bool {
	s.waitMu.Lock()
	defer s.waitMu.Unlock()
	return s.holds(old) && s.saveWait(next) == nil
}

func (s *Service) holds(w LimitWait) bool {
	current, ok := s.Wait(w.SessionID)
	return ok && current.TurnID == w.TurnID && current.ResumeAt.Equal(w.ResumeAt)
}

// QuotaReset reads the agent's plan limits afresh: whether one is used up, and
// when the last used-up one resets, or zero when that is unknown.
func (s *Service) QuotaReset(ctx context.Context, agent, modelProvider string) (bool, time.Time) {
	if s.quota == nil {
		return false, time.Time{}
	}
	id := strings.ToLower(agent)
	switch provider := strings.ToLower(modelProvider); {
	case provider == "", provider == id, provider == "openai" && id == "codex", provider == "anthropic" && id == "claude":
	default:
		id = provider
	}
	now := s.now()
	reached, unknown := false, false
	var reset time.Time
	for _, q := range s.quota.Snapshot(ctx, true).Providers {
		if q.Provider != id {
			continue
		}
		for _, w := range []*quota.WindowQuota{q.Session, q.Weekly} {
			if w == nil || w.RemainingPercent == nil || *w.RemainingPercent > 0 || w.ResetsAt != nil && !w.ResetsAt.After(now) {
				continue
			}
			reached = true
			if w.ResetsAt == nil {
				unknown = true
			} else if w.ResetsAt.After(reset) {
				reset = *w.ResetsAt
			}
		}
	}
	if unknown {
		reset = time.Time{}
	}
	return reached, reset
}

// UsableReset reports whether at is a reset time worth waiting for.
func UsableReset(at, now time.Time) bool {
	return at.After(now) && at.Sub(now) <= maxResetWait
}

var (
	resetEpoch = regexp.MustCompile(`limit reached\|(\d{10})\b`)
	resetStamp = regexp.MustCompile(`(?i)(?:resets?(?: at)?|try again (?:at|after))\s+(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2}))`)
	resetAfter = regexp.MustCompile(`(?i)(?:try again in|resets? in|retry after)\s+((?:\d+\s*(?:days?|hours?|hrs?|minutes?|mins?|seconds?|secs?|d|h|m|s)\b(?:,?\s*and\s+|,?\s*))*\d+\s*(?:days?|hours?|hrs?|minutes?|mins?|seconds?|secs?|d|h|m|s)\b)`)
	resetPart  = regexp.MustCompile(`(?i)(\d+)\s*([dhms])`)
	resetClock = regexp.MustCompile(`(?i:resets?(?: at)?)\s+(?:((?i:jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec))[a-z]*\.? (\d{1,2}),?\s+(?:at\s+)?)?(\d{1,2})(?::(\d{2}))?\s*((?i:am|pm))\s*\(([A-Za-z]+(?:/[A-Za-z0-9_+\-]+)*)\)`)
)

// ResetInMessage is the reset time a limit notice states, or zero when it
// cannot be read without guessing: a clock time counts only with its zone.
func ResetInMessage(text string, now time.Time) time.Time {
	if m := resetEpoch.FindStringSubmatch(text); m != nil {
		seconds, _ := strconv.ParseInt(m[1], 10, 64)
		return time.Unix(seconds, 0)
	}
	if m := resetStamp.FindStringSubmatch(text); m != nil {
		at, _ := time.Parse(time.RFC3339, m[1])
		return at
	}
	if m := resetAfter.FindStringSubmatch(text); m != nil {
		units := map[string]time.Duration{"d": 24 * time.Hour, "h": time.Hour, "m": time.Minute, "s": time.Second}
		var total time.Duration
		for _, part := range resetPart.FindAllStringSubmatch(m[1], -1) {
			n, _ := strconv.Atoi(part[1])
			total += time.Duration(n) * units[strings.ToLower(part[2])]
		}
		return now.Add(total)
	}
	m := resetClock.FindStringSubmatch(text)
	if m == nil {
		return time.Time{}
	}
	zone, err := time.LoadLocation(m[6])
	hour, _ := strconv.Atoi(m[3])
	minute, _ := strconv.Atoi(m[4])
	if err != nil || hour < 1 || hour > 12 || minute > 59 {
		return time.Time{}
	}
	hour %= 12
	if strings.EqualFold(m[5], "pm") {
		hour += 12
	}
	local := now.In(zone)
	year, month, day := local.Date()
	if m[1] != "" {
		named, _ := time.Parse("Jan", strings.ToUpper(m[1][:1])+strings.ToLower(m[1][1:]))
		month = named.Month()
		day, _ = strconv.Atoi(m[2])
	}
	at := time.Date(year, month, day, hour, minute, 0, 0, zone)
	if at.After(now) {
		return at
	}
	if m[1] != "" {
		return at.AddDate(1, 0, 0)
	}
	return at.AddDate(0, 0, 1)
}
