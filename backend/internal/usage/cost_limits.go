package usage

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// MaxLimitINR is the largest spend limit accepted (10 crore rupees).
const MaxLimitINR = 100_000_000

// Limits are spend limits in INR; zero means no limit.
type Limits struct {
	DailyINR   float64 `json:"daily_inr"`
	MonthlyINR float64 `json:"monthly_inr"`
}

func (l Limits) Validate() error {
	for name, v := range map[string]float64{"daily_inr": l.DailyINR, "monthly_inr": l.MonthlyINR} {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > MaxLimitINR {
			return fmt.Errorf("%s must be between 0 and %d", name, MaxLimitINR)
		}
	}
	return nil
}

// LimitsPath is the limits file under the jaz data root.
func LimitsPath(root string) string {
	return filepath.Join(strings.TrimSpace(root), "spend_limits.json")
}

type LimitStore struct{ path string }

func NewLimitStore(path string) *LimitStore { return &LimitStore{path: path} }

// Load returns zero limits when the file does not exist.
func (s *LimitStore) Load() (Limits, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return Limits{}, nil
	}
	if err != nil {
		return Limits{}, err
	}
	var l Limits
	if err := json.Unmarshal(data, &l); err != nil {
		return Limits{}, fmt.Errorf("spend limits file is corrupt: %w", err)
	}
	if err := l.Validate(); err != nil {
		return Limits{}, err
	}
	return l, nil
}

// Save validates then writes atomically (temp file, fsync, rename).
func (s *LimitStore) Save(l Limits) error {
	if err := l.Validate(); err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "spend_limits-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, s.path)
}

type AlertState string

const (
	AlertNone     AlertState = "none" // no limit set
	AlertOK       AlertState = "ok"
	AlertWarn     AlertState = "warn"     // >= 80%
	AlertExceeded AlertState = "exceeded" // >= 100%
)

const warnFraction = 0.8

type Alert struct {
	Period   string     `json:"period"`
	LimitINR float64    `json:"limit_inr"`
	SpentINR float64    `json:"spent_inr"`
	Percent  float64    `json:"percent"`
	State    AlertState `json:"state"`
	Label    string     `json:"label"`
	// Partial is set when some usage had no known price, so spend is a floor.
	Partial bool `json:"partial,omitempty"`
}

func Evaluate(period string, limit, spent float64) Alert {
	a := Alert{Period: period, LimitINR: limit, SpentINR: spent, Label: LabelEstimate, State: AlertNone}
	if limit <= 0 {
		return a
	}
	a.Percent = spent / limit * 100
	switch {
	case spent >= limit:
		a.State = AlertExceeded
	case spent >= limit*warnFraction:
		a.State = AlertWarn
	default:
		a.State = AlertOK
	}
	return a
}
