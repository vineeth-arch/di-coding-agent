package failover

import (
	"sync"
	"testing"
	"time"
)

// Regression for R1: a successful turn must keep handoff history (the recovery
// view reads it) while the per-run cap only counts handoffs after the success.
func TestResetHandoffsKeepsHistoryAndResetsCap(t *testing.T) {
	svc := NewService(&memSettings{}, fakeDirectory{}, fakeQuota{}, &fakeRuntime{})
	clock := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { clock = clock.Add(time.Second); return clock }

	rec := func() HandoffRecord {
		return HandoffRecord{Timestamp: svc.now(), FromProvider: "codex", ToProvider: "claude"}
	}
	if _, err := svc.UpdateCheckpoint("s1", func(cp *TaskCheckpoint) {
		cp.HandoffHistory = append(cp.HandoffHistory, rec(), rec())
	}); err != nil {
		t.Fatal(err)
	}
	svc.ResetHandoffs("s1")
	cp, err := svc.LoadCheckpoint("s1")
	if err != nil {
		t.Fatal(err)
	}
	if len(cp.HandoffHistory) != 2 {
		t.Fatalf("history cleared: %d records", len(cp.HandoffHistory))
	}
	if got := handoffsSinceSuccess(cp); got != 0 {
		t.Fatalf("cap count after success = %d, want 0", got)
	}
	_, _ = svc.UpdateCheckpoint("s1", func(cp *TaskCheckpoint) { cp.HandoffHistory = append(cp.HandoffHistory, rec()) })
	cp, _ = svc.LoadCheckpoint("s1")
	if got := handoffsSinceSuccess(cp); got != 1 {
		t.Fatalf("cap count after new handoff = %d, want 1", got)
	}
}

// Regression for R2: concurrent writers must not lose each other's updates.
func TestUpdateCheckpointSerialisesWriters(t *testing.T) {
	svc := NewService(&memSettings{}, fakeDirectory{}, fakeQuota{}, &fakeRuntime{})
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = svc.UpdateCheckpoint("s2", func(cp *TaskCheckpoint) { cp.OpenTasks = append(cp.OpenTasks, "t") })
		}()
	}
	wg.Wait()
	cp, err := svc.LoadCheckpoint("s2")
	if err != nil {
		t.Fatal(err)
	}
	if len(cp.OpenTasks) != 40 {
		t.Fatalf("lost updates: %d of 40", len(cp.OpenTasks))
	}
}

func TestHandoffHistoryIsCapped(t *testing.T) {
	svc := NewService(&memSettings{}, fakeDirectory{}, fakeQuota{}, &fakeRuntime{})
	cp, _ := svc.UpdateCheckpoint("s3", func(cp *TaskCheckpoint) {
		for i := 0; i < maxHandoffHistory+10; i++ {
			cp.HandoffHistory = append(cp.HandoffHistory, HandoffRecord{})
		}
	})
	if len(cp.HandoffHistory) != maxHandoffHistory {
		t.Fatalf("history len = %d, want %d", len(cp.HandoffHistory), maxHandoffHistory)
	}
}
