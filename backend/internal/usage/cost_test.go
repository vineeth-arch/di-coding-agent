package usage

import (
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

func costEvent(session, provider, model string, at time.Time, u storage.Usage) storage.UsageEvent {
	return storage.UsageEvent{SessionID: session, Runtime: storage.RuntimeACP, Agent: "a", ModelProvider: provider,
		Model: model, Usage: u, Source: storage.UsageEventSourceTurn, CreatedAt: at}
}

func TestCostSummaryRangesAndUnknown(t *testing.T) {
	t.Setenv("DI_USD_INR", "100")
	loc := time.UTC
	now := time.Date(2026, 6, 16, 12, 0, 0, 0, loc)
	m := 1_000_000
	store := &fakeUsageEventStore{events: []storage.UsageEvent{
		costEvent("s1", "ollama", "llama3", now, storage.Usage{InputTokens: int64(m)}),
		costEvent("s1", "mystery", "zzz", now, storage.Usage{InputTokens: 50}),
		costEvent("s2", "openai", "gpt-5", now.AddDate(0, 0, -3), storage.Usage{OutputTokens: int64(m)}),
	}}
	s := NewService(store)
	s.now = func() time.Time { return now }

	today, err := s.CostSummary(CostToday, loc)
	if err != nil {
		t.Fatal(err)
	}
	if today.Total.INR != 0 || today.Complete || len(today.UnknownModels) != 1 || today.UnknownTokens != 50 {
		t.Fatalf("today = %+v", today)
	}
	week, _ := s.CostSummary(Cost7d, loc)
	p, _, _ := LookupPrice("openai", "gpt-5")
	if !near(week.Total.INR, p.Output*100) || week.Total.Label != LabelEstimate {
		t.Fatalf("week = %+v want %v", week.Total, p.Output*100)
	}
	if _, err := s.CostSummary("90d", loc); err == nil {
		t.Fatal("want invalid range error")
	}
}

func TestSessionAndDayCost(t *testing.T) {
	t.Setenv("DI_USD_INR", "100")
	now := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	store := &fakeUsageEventStore{events: []storage.UsageEvent{
		costEvent("s1", "openai", "gpt-5", now, storage.Usage{OutputTokens: 1_000_000}),
		costEvent("s2", "openai", "gpt-5", now.AddDate(0, 0, -1), storage.Usage{OutputTokens: 1_000_000}),
	}}
	s := NewService(store)
	s.now = func() time.Time { return now }
	p, _, _ := LookupPrice("openai", "gpt-5")

	sc, err := s.SessionCost("s1")
	if err != nil || !near(sc.Total.INR, p.Output*100) {
		t.Fatalf("session = %+v err=%v", sc, err)
	}
	dc, err := s.DayCost(time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), time.UTC)
	if err != nil || !near(dc.Total.INR, p.Output*100) {
		t.Fatalf("day = %+v err=%v", dc, err)
	}
}

func TestSpendAlertsUseTodayAndMonth(t *testing.T) {
	t.Setenv("DI_USD_INR", "100")
	now := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	p, _, _ := LookupPrice("openai", "gpt-5")
	perM := p.Output * 100 // INR for 1M output tokens
	store := &fakeUsageEventStore{events: []storage.UsageEvent{
		costEvent("a", "openai", "gpt-5", now, storage.Usage{OutputTokens: 1_000_000}),
		costEvent("b", "openai", "gpt-5", now.AddDate(0, 0, -5), storage.Usage{OutputTokens: 1_000_000}),
		costEvent("c", "openai", "gpt-5", now.AddDate(0, -1, 0), storage.Usage{OutputTokens: 1_000_000}), // last month
	}}
	s := NewService(store)
	s.now = func() time.Time { return now }
	alerts, err := s.SpendAlerts(Limits{DailyINR: perM, MonthlyINR: perM * 4}, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if alerts.Daily.State != AlertExceeded || !near(alerts.Daily.SpentINR, perM) {
		t.Fatalf("daily = %+v", alerts.Daily)
	}
	if alerts.Monthly.State != AlertOK || !near(alerts.Monthly.SpentINR, 2*perM) {
		t.Fatalf("monthly = %+v", alerts.Monthly)
	}
}
