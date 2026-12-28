package failover

import (
	"context"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/quota"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

const antigravityLimit = "Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 3h14m18s."

func TestAntigravityLimitIsAnExhaustedQuota(t *testing.T) {
	if got := ClassifyFailure(antigravityLimit, 0, "").Category; got != FailureQuotaExhausted {
		t.Fatalf("category = %s", got)
	}
}

func TestResetInMessageReadsOnlyUnambiguousTimes(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]time.Time{
		"You've hit your limit · resets 3pm (Europe/Berlin)":          time.Date(2026, 12, 28, 15, 0, 0, 0, berlin),
		"You've hit your limit · resets 9:30am (Europe/Berlin)":       time.Date(2026, 12, 29, 9, 30, 0, 0, berlin),
		"You've hit your limit · resets Jan 2, 4pm (Europe/Berlin)":   time.Date(2027, 1, 2, 16, 0, 0, 0, berlin),
		"Claude AI usage limit reached|1798473600":                    time.Unix(1798473600, 0),
		"usage limit reached, try again in 2 days 3 hours 5 minutes.": now.Add(51*time.Hour + 5*time.Minute),
		"usage_limit_reached: resets in 3h 20m":                       now.Add(3*time.Hour + 20*time.Minute),
		// As Antigravity wrote it.
		antigravityLimit: now.Add(3*time.Hour + 14*time.Minute + 18*time.Second),
		"usage limit reached, try again at 2026-12-28T18:00:00+05:30": time.Date(2026, 12, 28, 12, 30, 0, 0, time.UTC),
		"You've hit your limit · resets 3pm":                          {},
		"usage limit reached, try again at 3:05 PM":                   {},
		"usage limit reached, try again in 1.5 hours":                 {},
		"usage limit reached":                                         {},
		"You've hit your limit · resets 3pm (Mars/Base)":              {},
	} {
		if got := ResetInMessage(text, now); !got.Equal(want) {
			t.Errorf("%q = %v, want %v", text, got, want)
		}
	}
}

func TestUsableResetRefusesThePastAndMoreThanEightDaysAhead(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	for at, want := range map[time.Time]bool{
		{}:                            false,
		now.Add(-time.Minute):         false,
		now:                           false,
		now.Add(time.Minute):          true,
		now.Add(8 * 24 * time.Hour):   true,
		now.Add(8*24*time.Hour + 1e9): false,
	} {
		if got := UsableReset(at, now); got != want {
			t.Errorf("%v = %v, want %v", at, got, want)
		}
	}
}

type stubQuota []quota.ProviderQuota

func (q stubQuota) Snapshot(context.Context, bool) quota.DashboardSnapshot {
	return quota.DashboardSnapshot{Providers: q}
}

func TestQuotaResetIsTheLatestOfTheExhaustedWindows(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	zero, some := 0.0, 40.0
	soon, later, past := now.Add(time.Hour), now.Add(48*time.Hour), now.Add(-time.Hour)
	window := func(rem *float64, at *time.Time) *quota.WindowQuota {
		return &quota.WindowQuota{RemainingPercent: rem, ResetsAt: at}
	}
	for name, tc := range map[string]struct {
		agent, provider string
		session, weekly *quota.WindowQuota
		reached         bool
		reset           time.Time
	}{
		"session out":            {"claude", "claude", window(&zero, &soon), window(&some, &later), true, soon},
		"both out":               {"claude", "", window(&zero, &soon), window(&zero, &later), true, later},
		"allowance left":         {"claude", "", window(&some, &soon), nil, false, time.Time{}},
		"already reset":          {"claude", "", window(&zero, &past), nil, false, time.Time{}},
		"out, reset unknown":     {"claude", "", window(&zero, &soon), window(&zero, nil), true, time.Time{}},
		"another provider's cap": {"claude", "openrouter", window(&zero, &soon), nil, false, time.Time{}},
	} {
		s := NewService(nil, nil, stubQuota{{Provider: "claude", Session: tc.session, Weekly: tc.weekly}}, nil)
		s.SetClock(func() time.Time { return now })
		reached, reset := s.QuotaReset(context.Background(), tc.agent, tc.provider)
		if reached != tc.reached || !reset.Equal(tc.reset) {
			t.Errorf("%s: reached=%v reset=%v, want %v %v", name, reached, reset, tc.reached, tc.reset)
		}
	}
}

func TestAWaitSurvivesARestartAndIsTakenOnce(t *testing.T) {
	root := t.TempDir()
	store, err := sqlitestore.New(root)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 28, 14, 30, 0, 0, time.UTC)
	w := LimitWait{SessionID: "t", TurnID: "turn", TurnStartedAt: at.Add(-time.Hour), Agent: "claude", ResumeAt: at}
	if err := NewService(store, nil, nil, nil).SaveWait(w); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if store, err = sqlitestore.New(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	s := NewService(store, nil, nil, nil)
	waits, err := s.Waits()
	if err != nil || len(waits) != 1 || !waits[0].ResumeAt.Equal(at) || !waits[0].TurnStartedAt.Equal(w.TurnStartedAt) {
		t.Fatalf("waits after restart = %+v, %v", waits, err)
	}
	if list, err := s.ListCheckpoints(); err != nil || len(list) != 0 {
		t.Fatalf("a wait is not a checkpoint: %v %v", list, err)
	}
	moved := waits[0]
	moved.ResumeAt, moved.Reschedules = at.Add(time.Hour), 1
	if !s.MoveWait(waits[0], moved) || s.TakeWait(waits[0]) {
		t.Fatal("a moved wait must not be taken at its old time")
	}
	if !s.TakeWait(moved) || s.TakeWait(moved) || s.MoveWait(moved, waits[0]) {
		t.Fatal("a wait must be taken exactly once and never come back")
	}
	if _, ok := s.Wait("t"); ok {
		t.Fatal("taken wait still stored")
	}
}

func TestResumeAfterResetIsOnUnlessTurnedOff(t *testing.T) {
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	s := NewService(store, nil, nil, nil)
	if _, err := store.SaveSetting(settingsNamespace, policyKey, []byte(`{"mode":"auto_safe_fallback"}`)); err != nil {
		t.Fatal(err)
	}
	if !s.Policy().ResumeAfterReset {
		t.Fatal("a policy saved before the switch existed must keep it on")
	}
}
