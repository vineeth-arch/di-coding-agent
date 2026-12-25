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

// ModelCost is the cost of one provider/model. Cost.Known is false when the
// model has no price.
type ModelCost struct {
	ModelProvider string
	Model         string
	Usage         UsageTotals
	Cost          Cost
}

// CostBreakdown is the cost of a set of usage events.
type CostBreakdown struct {
	Range         string
	Rate          Rate
	Models        []ModelCost
	Total         Cost // known models only
	Complete      bool // false when some usage had no known price
	UnknownModels []string
	UnknownTokens int64 // input+output tokens of unpriced usage
}

type costKey struct{ provider, model string }

func breakdown(events []storage.UsageEvent, keep func(storage.UsageEvent) bool) CostBreakdown {
	groups := map[costKey]*UsageTotals{}
	for _, e := range events {
		if e.Source != storage.UsageEventSourceTurn || (e.Runtime != storage.RuntimeACP && e.Runtime != "cloud") || !keep(e) {
			continue
		}
		k := costKey{e.ModelProvider, e.Model}
		if groups[k] == nil {
			groups[k] = &UsageTotals{}
		}
		AddDaily(groups[k], e.Usage)
	}
	out := CostBreakdown{Rate: CurrentRate(), Complete: true}
	for k, u := range groups {
		mc := ModelCost{ModelProvider: k.provider, Model: k.model, Usage: *u, Cost: EstimateCost(k.provider, k.model, *u)}
		out.Models = append(out.Models, mc)
		if mc.Cost.Known {
			out.Total.add(mc.Cost)
		} else if u.InputOutputTokens() > 0 || u.CachedInputTokens > 0 {
			out.Complete = false
			out.UnknownModels = append(out.UnknownModels, k.model)
			out.UnknownTokens += u.InputTokens + u.OutputTokens
		}
	}
	if out.Total.Label == "" {
		out.Total = Cost{Known: true, Label: LabelEstimate}
	}
	sort.Slice(out.Models, func(i, j int) bool {
		a, b := out.Models[i], out.Models[j]
		if a.Cost.INR != b.Cost.INR {
			return a.Cost.INR > b.Cost.INR
		}
		if a.ModelProvider != b.ModelProvider {
			return a.ModelProvider < b.ModelProvider
		}
		return a.Model < b.Model
	})
	sort.Strings(out.UnknownModels)
	return out
}

func (s Service) costWindow(start, end time.Time, keep func(storage.UsageEvent) bool) (CostBreakdown, error) {
	if s.store == nil {
		return CostBreakdown{}, ErrUnsupported
	}
	events, err := s.usageEvents(start, end)
	if err != nil {
		return CostBreakdown{}, err
	}
	return breakdown(events, func(e storage.UsageEvent) bool {
		return !e.CreatedAt.Before(start) && e.CreatedAt.Before(end) && keep(e)
	}), nil
}

func all(storage.UsageEvent) bool { return true }

// CostSummary costs "today", "7d" or "30d" (calendar days in loc, nil = local).
func (s Service) CostSummary(rng string, loc *time.Location) (CostBreakdown, error) {
	days, ok := costRangeDays[rng]
	if !ok {
		return CostBreakdown{}, ErrInvalidCostRange
	}
	w, err := DailyQuery{Days: days, Location: loc}.window(s.currentTime())
	if err != nil {
		return CostBreakdown{}, err
	}
	start, end := w.bounds()
	b, err := s.costWindow(start, end, all)
	b.Range = rng
	return b, err
}

// DayCost costs one calendar day (only its Y/M/D are used) in loc.
func (s Service) DayCost(date time.Time, loc *time.Location) (CostBreakdown, error) {
	return s.rangeCost(date, date, loc)
}

func (s Service) rangeCost(first, last time.Time, loc *time.Location) (CostBreakdown, error) {
	w, err := DailyQuery{Range: &DateRange{Start: first, End: last}, Location: loc}.window(s.currentTime())
	if err != nil {
		return CostBreakdown{}, err
	}
	start, end := w.bounds()
	return s.costWindow(start, end, all)
}

// SessionCost costs one session/task over the last five years of events.
func (s Service) SessionCost(sessionID string) (CostBreakdown, error) {
	now := s.currentTime()
	return s.costWindow(now.AddDate(-5, 0, 0), now.Add(24*time.Hour), func(e storage.UsageEvent) bool {
		return e.SessionID == sessionID
	})
}

// AlertSet holds the daily and monthly evaluations.
type AlertSet struct {
	Daily   Alert `json:"daily"`
	Monthly Alert `json:"monthly"`
}

// SpendAlerts evaluates limits against today's and month-to-date spend.
func (s Service) SpendAlerts(l Limits, loc *time.Location) (AlertSet, error) {
	var out AlertSet
	if loc == nil {
		loc = time.Local
	}
	now := s.currentTime().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	monthStart := today.AddDate(0, 0, 1-now.Day())
	day, err := s.rangeCost(today, today, loc)
	if err != nil {
		return out, err
	}
	month, err := s.rangeCost(monthStart, today, loc)
	if err != nil {
		return out, err
	}
	out.Daily = Evaluate("daily", l.DailyINR, day.Total.INR)
	out.Daily.Partial = !day.Complete
	out.Monthly = Evaluate("monthly", l.MonthlyINR, month.Total.INR)
	out.Monthly.Partial = !month.Complete
	return out, nil
}
