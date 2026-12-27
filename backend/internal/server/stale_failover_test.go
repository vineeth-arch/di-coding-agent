package server

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/sessionlock"
	"github.com/gluonfield/jaz/backend/internal/storage"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

// staleHook runs a step between the failed turn and the failover that follows.
type staleHook struct {
	testAutoFailoverAdapter
	meanwhile, during func()
	tried             *atomic.Int32
}

func (h staleHook) ShouldAttempt(storage.Session, string, bool) bool {
	h.meanwhile()
	return true
}

func (h staleHook) TryAutoFailover(context.Context, storage.Session, string, bool) (string, string, string, bool) {
	h.tried.Add(1)
	h.during()
	return "continue", "claude", "", true
}

func TestFailoverNeverActsForATurnTheUserHasMovedPast(t *testing.T) {
	queued := func(store *sqlitestore.Store, id string) {
		if err := store.QueueTurn(storage.TurnDelivery{SessionID: id, Message: storage.NewQueuedMessage("do this instead", nil)}); err != nil {
			t.Error(err)
		}
	}
	start := func(store *sqlitestore.Store, id string) {
		time.Sleep(2 * time.Millisecond)
		if err := store.StartSessionTurn(id, storage.Turn{}); err != nil {
			t.Error(err)
		}
	}
	finished := func(store *sqlitestore.Store, id string) {
		start(store, id)
		if err := store.FinishSessionTurn(id, storage.StatusIdle, "", time.Now().UTC(), nil); err != nil {
			t.Error(err)
		}
	}
	nothing := func(*sqlitestore.Store, string) {}
	for name, tc := range map[string]struct {
		meanwhile, during func(*sqlitestore.Store, string)
		tried             int32
	}{
		"newer turn running":       {start, nothing, 0},
		"newer turn already done":  {finished, nothing, 0},
		"queued user message":      {queued, nothing, 0},
		"newer turn during switch": {nothing, start, 1},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			store, err := sqlitestore.New(root)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = store.Close() })
			session, err := store.CreateSession(storage.CreateSession{
				Runtime:    storage.RuntimeACP,
				RuntimeRef: &storage.RuntimeRef{Type: storage.RuntimeACP, Agent: acp.AgentCodex, Cwd: root},
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := store.StartSessionTurn(session.ID, storage.Turn{}); err != nil {
				t.Fatal(err)
			}
			tried := &atomic.Int32{}
			fakeACP := &fakeACPManager{job: acp.Job{ID: session.ID, ACPAgent: acp.AgentCodex, State: acp.StateFailed}}
			srv := &Server{Store: store, ACP: fakeACP, Locks: sessionlock.New(), AutoFailover: staleHook{
				meanwhile: func() { tc.meanwhile(store, session.ID) },
				during:    func() { tc.during(store, session.ID) },
				tried:     tried,
			}}
			srv.HandleACPTurnFinished(context.Background(), acp.Job{ID: session.ID, ACPAgent: acp.AgentCodex, State: acp.StateFailed, Error: "usage_limit_reached"})
			time.Sleep(300 * time.Millisecond)

			if got := tried.Load(); got != tc.tried {
				t.Errorf("failover attempts = %d, want %d", got, tc.tried)
			}
			fakeACP.mu.Lock()
			defer fakeACP.mu.Unlock()
			if fakeACP.internalCalls != 0 || fakeACP.internal.Message != "" {
				t.Errorf("queued a continuation %q", fakeACP.internal.Message)
			}
			updated, err := store.LoadSession(session.ID)
			if err != nil {
				t.Fatal(err)
			}
			for _, message := range updated.QueuedMessages {
				if message.Text == "continue" {
					t.Error("continuation waits behind the newer turn")
				}
			}
		})
	}
}
