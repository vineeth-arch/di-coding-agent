package usage

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// MaxLimitINR is the largest spend limit accepted (10 crore rupees).
const MaxLimitINR = 100_000_000

// ErrCorruptLimits means the limits file exists but cannot be used.
var ErrCorruptLimits = errors.New("spend limits file is corrupt")

// Limits are spend limits in INR; zero means no limit.
type Limits struct {
	DailyINR   float64 `json:"daily_inr"`
	MonthlyINR float64 `json:"monthly_inr"`
}

func validLimit(name string, v float64) error {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > MaxLimitINR {
		return fmt.Errorf("%s must be between 0 and %d", name, MaxLimitINR)
	}
	return nil
}

// ValidateField checks one named limit (daily_inr or monthly_inr).
func (Limits) ValidateField(name string, v float64) error { return validLimit(name, v) }

func (l Limits) Validate() error {
	if err := validLimit("daily_inr", l.DailyINR); err != nil {
		return err
	}
	return validLimit("monthly_inr", l.MonthlyINR)
}

// LimitsPath is the limits file under the jaz data root.
func LimitsPath(root string) string {
	return filepath.Join(strings.TrimSpace(root), "spend_limits.json")
}

type LimitStore struct {
	mu   sync.Mutex
	path string
}

func NewLimitStore(path string) *LimitStore { return &LimitStore{path: path} }

// Load returns zero limits when the file does not exist and an error wrapping
// ErrCorruptLimits when it cannot be parsed or validated.
func (s *LimitStore) Load() (Limits, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

func (s *LimitStore) load() (Limits, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return Limits{}, nil
	}
	if err != nil {
		return Limits{}, err
	}
	var l Limits
	if err := json.Unmarshal(data, &l); err != nil {
		return Limits{}, fmt.Errorf("%w: %v", ErrCorruptLimits, err)
	}
	if err := l.Validate(); err != nil {
		return Limits{}, fmt.Errorf("%w: %v", ErrCorruptLimits, err)
	}
	return l, nil
}

// Save validates then writes atomically.
func (s *LimitStore) Save(l Limits) error {
	if err := l.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write(l)
}

// Patch merges the non-nil fields into the stored limits and saves them. A
// corrupt stored file is replaced.
func (s *LimitStore) Patch(daily, monthly *float64) (Limits, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.load()
	if err != nil && !errors.Is(err, ErrCorruptLimits) {
		return Limits{}, err
	}
	if daily != nil {
		cur.DailyINR = *daily
	}
	if monthly != nil {
		cur.MonthlyINR = *monthly
	}
	if err := cur.Validate(); err != nil {
		return Limits{}, err
	}
	return cur, s.write(cur)
}

// write saves via temp file, fsync, rename, then fsyncs the directory.
func (s *LimitStore) write(l Limits) error {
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
	if err := os.Rename(tmpPath, s.path); err != nil {
		return err
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

type AlertState string

const (
	AlertNone     AlertState = "none"    // no limit set
	AlertUnknown  AlertState = "unknown" // spend not fully priced and below the warn level
	AlertOK       AlertState = "ok"
	AlertWarn     AlertState = "warn"     // >= 80%
	AlertExceeded AlertState = "exceeded" // >= 100%
)

type Alert struct {
	Period        string     `json:"period"`
	LimitINR      float64    `json:"limit_inr"`
	SpentINR      float64    `json:"spent_inr"`
	Percent       float64    `json:"percent"`
	State         AlertState `json:"state"`
	Label         string     `json:"label"`
	Partial       bool       `json:"partial,omitempty"`
	UnknownModels []string   `json:"unknown_models,omitempty"`
}

// Evaluate compares spend with a limit in integer paise: warn at 80%
// (spent*5 >= limit*4), exceeded at 100%. Spend that is not fully priced
// reports "unknown" below the warn level, since the true spend may be higher.
func Evaluate(period string, limitINR float64, spent Cost) Alert {
	a := Alert{Period: period, LimitINR: limitINR, Label: LabelEstimate, State: AlertNone,
		Partial: spent.Partial, UnknownModels: spent.UnknownModels}
	if spent.Known {
		a.SpentINR = float64(spent.Paise) / 100
	}
	limit := int64(math.Round(limitINR * 100))
	if limit <= 0 {
		return a
	}
	if spent.Known {
		a.Percent = math.Round(float64(spent.Paise)*1000/float64(limit)) / 10
	}
	switch {
	case spent.Known && spent.Paise >= limit:
		a.State = AlertExceeded
	case spent.Known && spent.Paise*5 >= limit*4:
		a.State = AlertWarn
	case !spent.Known || spent.Partial:
		a.State = AlertUnknown
	default:
		a.State = AlertOK
	}
	return a
}
