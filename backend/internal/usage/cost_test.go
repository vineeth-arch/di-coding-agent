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

func costSvc(now time.Time, events ...storage.UsageEvent) Service {
	s := NewService(&fakeUsageEventStore{events: events})
	s.now = func() time.Time { return now }
	return s
}

func TestCostSummaryRangesAndUnknown(t *testing.T) {
	t.Setenv("DI_USD_INR", "100")
	loc := time.UTC
	now := time.Date(2026, 6, 16, 12, 0, 0, 0, loc)
	m := int64(1_000_000)
	s := costSvc(now,
		costEvent("s1", "ollama", "llama3", now, storage.Usage{InputTokens: m}),
		costEvent("s1", "mystery", "zzz", now, storage.Usage{InputTokens: 50}),
		costEvent("s2", "openai", "gpt-5", now.AddDate(0, 0, -3), storage.Usage{OutputTokens: m}),
	)
	today, err := s.CostSummary(CostToday, loc)
	if err != nil {
		t.Fatal(err)
	}
	// local is priced (free); mystery is unknown -> partial with numbers kept.
	if !today.Total.Known || today.Total.INR != 0 || !today.Total.Partial || today.Complete ||
		len(today.Total.UnknownModels) != 1 || today.UnknownTokens != 50 || len(today.Notes) == 0 {
		t.Fatalf("today = %+v", today)
	}
	week, _ := s.CostSummary(Cost7d, loc)
	p, _, _ := LookupPrice("openai", "gpt-5")
	if !near(week.Total.INR, p.Output*100) || week.Total.Label != LabelEstimate || !week.Total.Partial {
		t.Fatalf("week = %+v want %v", week.Total, p.Output*100)
	}
	if _, err := s.CostSummary("90d", loc); err != ErrInvalidCostRange {
		t.Fatalf("err = %v", err)
	}
}

func TestCostNothingPricedIsUnknownNotZero(t *testing.T) {
	now := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	s := costSvc(now, costEvent("s", "mystery", "zzz", now, storage.Usage{InputTokens: 50}))
	b, err := s.CostSummary(CostToday, time.UTC)
	if err != nil || b.Total.Known || !b.Total.Partial {
		t.Fatalf("%+v %v", b.Total, err)
	}
	empty, _ := costSvc(now).CostSummary(CostToday, time.UTC)
	if !empty.Total.Known || empty.Total.INR != 0 || empty.Total.Partial {
		t.Fatalf("empty = %+v", empty.Total)
	}
}

func TestCostCountsAllRuntimes(t *testing.T) {
	t.Setenv("DI_USD_INR", "100")
	now := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	e := costEvent("s", "openai", "gpt-5", now, storage.Usage{OutputTokens: 1_000_000})
	e.Runtime = "native"
	b, _ := costSvc(now, e).CostSummary(CostToday, time.UTC)
	if b.Total.INR == 0 {
		t.Fatalf("non-ACP runtime skipped: %+v", b.Total)
	}
}

func TestCostHaikuTierPerEvent(t *testing.T) {
	t.Setenv("DI_USD_INR", "100")
	now := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	// Two small turns stay low tier even though their sum exceeds 100K.
	s := costSvc(now,
		costEvent("a", "anthropic", "claude-haiku-5-5", now, storage.Usage{InputTokens: 80_000}),
		costEvent("b", "anthropic", "claude-haiku-5-5", now, storage.Usage{InputTokens: 80_000}),
	)
	b, _ := s.CostSummary(CostToday, time.UTC)
	if want := 160_000 * 0.10 / 1e6 * 100; !near(b.Total.INR, float64(int64(want*100+0.5))/100) {
		t.Fatalf("inr %v want %v", b.Total.INR, want)
	}
}

func TestDefaultTimezoneIsKolkata(t *testing.T) {
	// 2026-06-16 19:00 UTC is 00:30 on the 17th in Kolkata.
	now := time.Date(2026, 6, 16, 19, 0, 0, 0, time.UTC)
	ev := costEvent("s", "openai", "gpt-5", now.Add(-time.Hour), storage.Usage{OutputTokens: 1_000_000}) // 23:30 on the 16th IST
	b, _ := costSvc(now, ev).CostSummary(CostToday, nil)
	if b.Total.INR != 0 {
		t.Fatalf("event from IST yesterday counted today: %+v", b.Total)
	}
	b, _ = costSvc(now, ev).CostSummary(CostToday, time.UTC)
	if b.Total.INR == 0 {
		t.Fatal("UTC today should include it")
	}
}

func TestSessionAndDayCost(t *testing.T) {
	t.Setenv("DI_USD_INR", "100")
	now := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	s := costSvc(now,
		costEvent("s1", "openai", "gpt-5", now, storage.Usage{OutputTokens: 1_000_000}),
		costEvent("s2", "openai", "gpt-5", now.AddDate(0, 0, -1), storage.Usage{OutputTokens: 1_000_000}),
	)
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
	s := costSvc(now,
		costEvent("a", "openai", "gpt-5", now, storage.Usage{OutputTokens: 1_000_000}),
		costEvent("b", "openai", "gpt-5", now.AddDate(0, 0, -5), storage.Usage{OutputTokens: 1_000_000}),
		costEvent("c", "openai", "gpt-5", now.AddDate(0, -1, 0), storage.Usage{OutputTokens: 1_000_000}), // last month
	)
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

func TestSpendAlertsPartialPricing(t *testing.T) {
	t.Setenv("DI_USD_INR", "100")
	now := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	s := costSvc(now, costEvent("a", "mystery", "zzz", now, storage.Usage{InputTokens: 10}))
	alerts, _ := s.SpendAlerts(Limits{DailyINR: 100}, time.UTC)
	if alerts.Daily.State != AlertUnknown || !alerts.Daily.Partial || len(alerts.Daily.UnknownModels) != 1 {
		t.Fatalf("%+v", alerts.Daily)
	}
}
