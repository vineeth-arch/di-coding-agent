package usage

import (
	"errors"
	"sort"
	"time"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

const (
	CostToday = "today"
	Cost7d    = "7d"
	Cost30d   = "30d"
)

var ErrInvalidCostRange = errors.New("range must be one of today, 7d, 30d")

var costRangeDays = map[string]int{CostToday: 1, Cost7d: 7, Cost30d: 30}

// Notes attached to every cost summary.
var CostNotes = []string{
	"cache writes assumed 1.25× input (5-minute cache)",
	"reasoning tokens are assumed to be inside output tokens unless they exceed them",
}

// DefaultLocation is where "today" and "this month" are counted when the
// caller gives no timezone.
func DefaultLocation() *time.Location {
	if loc, err := time.LoadLocation("Asia/Kolkata"); err == nil {
		return loc
	}
	return time.FixedZone("IST", 5*3600+1800)
}

// ModelCost is the cost of one provider/model. Cost.Known is false when the
// model has no price.
type ModelCost struct {
	ModelProvider string
	Model         string
	Usage         UsageTotals
	Cost          Cost
}

// CostBreakdown is the cost of a set of usage events from every runtime.
type CostBreakdown struct {
	Range         string
	Rate          Rate
	Models        []ModelCost
	Total         Cost // Known=false when no usage could be priced
	Complete      bool // false when some usage had no known price
	UnknownModels []string
	UnknownTokens int64 // input+output tokens of unpriced usage
	Notes         []string
}

type costKey struct{ provider, model string }

type costGroup struct {
	usage UsageTotals
	micro int64
}

func breakdown(events []storage.UsageEvent, rate Rate, keep func(storage.UsageEvent) bool) CostBreakdown {
	groups := map[costKey]*costGroup{}
	for _, e := range events {
		if e.Source != storage.UsageEventSourceTurn || !keep(e) {
			continue
		}
		k := costKey{e.ModelProvider, e.Model}
		g := groups[k]
		if g == nil {
			g = &costGroup{}
			groups[k] = g
		}
		var turn UsageTotals
		AddDaily(&turn, e.Usage)
		AddDaily(&g.usage, e.Usage)
		if p, known, _ := LookupPrice(k.provider, k.model); known {
			g.micro += priceMicroUSD(p, turn)
		}
	}
	out := CostBreakdown{Rate: rate, Complete: true, Notes: CostNotes}
	var micro int64
	priced := false
	for k, g := range groups {
		mc := ModelCost{ModelProvider: k.provider, Model: k.model, Usage: g.usage}
		if _, known, _ := LookupPrice(k.provider, k.model); known {
			mc.Cost = newCost(g.micro, LabelEstimate, rate)
			micro += g.micro
			priced = true
		} else if g.usage.Countable() {
			out.Complete = false
			name := k.model
			if name == "" {
				name = "(unknown)"
			}
			out.UnknownModels = append(out.UnknownModels, name)
			out.UnknownTokens += g.usage.InputTokens + g.usage.OutputTokens
		}
		out.Models = append(out.Models, mc)
	}
	sort.Strings(out.UnknownModels)
	switch {
	case priced || out.Complete:
		out.Total = newCost(micro, LabelEstimate, rate)
		out.Total.Partial = !out.Complete
		out.Total.UnknownModels = out.UnknownModels
	default: // usage exists but none of it could be priced
		out.Total = Cost{UnknownModels: out.UnknownModels, Partial: true}
	}
	sort.Slice(out.Models, func(i, j int) bool {
		a, b := out.Models[i], out.Models[j]
		if a.Cost.MicroUSD != b.Cost.MicroUSD {
			return a.Cost.MicroUSD > b.Cost.MicroUSD
		}
		if a.ModelProvider != b.ModelProvider {
			return a.ModelProvider < b.ModelProvider
		}
		return a.Model < b.Model
	})
	return out
}

// Countable reports whether any tokens were recorded.
func (u UsageTotals) Countable() bool {
	return u.InputTokens+u.CachedInputTokens+u.CachedWriteTokens+u.OutputTokens+u.ReasoningOutputTokens > 0
}

func (s Service) costWindow(start, end time.Time, rate Rate, keep func(storage.UsageEvent) bool) (CostBreakdown, error) {
	if s.store == nil {
		return CostBreakdown{}, ErrUnsupported
	}
	events, err := s.usageEvents(start, end)
	if err != nil {
		return CostBreakdown{}, err
	}
	return breakdown(events, rate, func(e storage.UsageEvent) bool {
		return !e.CreatedAt.Before(start) && e.CreatedAt.Before(end) && keep(e)
	}), nil
}

func all(storage.UsageEvent) bool { return true }

// CostSummary costs "today", "7d" or "30d" (calendar days in loc, nil means
// Asia/Kolkata).
func (s Service) CostSummary(rng string, loc *time.Location) (CostBreakdown, error) {
	days, ok := costRangeDays[rng]
	if !ok {
		return CostBreakdown{}, ErrInvalidCostRange
	}
	if loc == nil {
		loc = DefaultLocation()
	}
	w, err := DailyQuery{Days: days, Location: loc}.window(s.currentTime())
	if err != nil {
		return CostBreakdown{}, err
	}
	start, end := w.bounds()
	b, err := s.costWindow(start, end, CurrentRate(), all)
	b.Range = rng
	return b, err
}

// DayCost costs one calendar day (only its Y/M/D are used) in loc.
func (s Service) DayCost(date time.Time, loc *time.Location) (CostBreakdown, error) {
	return s.rangeCost(date, date, loc, CurrentRate())
}

func (s Service) rangeCost(first, last time.Time, loc *time.Location, rate Rate) (CostBreakdown, error) {
	if loc == nil {
		loc = DefaultLocation()
	}
	w, err := DailyQuery{Range: &DateRange{Start: first, End: last}, Location: loc}.window(s.currentTime())
	if err != nil {
		return CostBreakdown{}, err
	}
	start, end := w.bounds()
	return s.costWindow(start, end, rate, all)
}

// SessionCost costs one session/task over the last five years of events.
func (s Service) SessionCost(sessionID string) (CostBreakdown, error) {
	now := s.currentTime()
	return s.costWindow(now.AddDate(-5, 0, 0), now.Add(24*time.Hour), CurrentRate(), func(e storage.UsageEvent) bool {
		return e.SessionID == sessionID
	})
}

// AlertSet holds the daily and monthly evaluations.
type AlertSet struct {
	Daily    Alert    `json:"daily"`
	Monthly  Alert    `json:"monthly"`
	Rate     Rate     `json:"rate"`
	Warnings []string `json:"warnings,omitempty"`
}

// SpendAlerts evaluates limits against today's and month-to-date spend.
func (s Service) SpendAlerts(l Limits, loc *time.Location) (AlertSet, error) {
	if loc == nil {
		loc = DefaultLocation()
	}
	rate := CurrentRate()
	now := s.currentTime().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	monthStart := today.AddDate(0, 0, 1-now.Day())
	day, err := s.rangeCost(today, today, loc, rate)
	if err != nil {
		return AlertSet{}, err
	}
	month, err := s.rangeCost(monthStart, today, loc, rate)
	if err != nil {
		return AlertSet{}, err
	}
	return AlertSet{
		Daily:   Evaluate("daily", l.DailyINR, day.Total),
		Monthly: Evaluate("monthly", l.MonthlyINR, month.Total),
		Rate:    rate,
	}, nil
}
