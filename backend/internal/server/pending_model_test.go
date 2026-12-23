package server

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/sessionlock"
	"github.com/gluonfield/jaz/backend/internal/storage"
	"github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

func newPendingModelThread(t *testing.T) (*Server, *fakeACPManager, *sqlite.Store, storage.Session) {
	t.Helper()
	store, err := sqlite.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	session, err := store.CreateSession(storage.CreateSession{
		Slug: "pending-model", Runtime: storage.RuntimeACP, Model: "original",
		RuntimeRef: &storage.RuntimeRef{Type: storage.RuntimeACP, Agent: "codex"},
	})
	if err != nil {
		t.Fatal(err)
	}
	manager := &fakeACPManager{spawnStore: store}
	return &Server{Store: store, ACP: manager, Locks: sessionlock.New()}, manager, store, session
}

func stagePick(t *testing.T, store *sqlite.Store, id string) {
	t.Helper()
	if err := store.StartSessionTurn(id, storage.Turn{ID: "current"}); err != nil {
		t.Fatal(err)
	}
	if err := store.StageThreadModel(context.Background(), id, storage.AgentSelection{Agent: "claude", Model: "picked", PreserveContext: true}); err != nil {
		t.Fatal(err)
	}
}

func TestInterruptedFinishKeepsPendingModelAndDoesNotWedgeTheThread(t *testing.T) {
	for _, status := range []string{storage.StatusIdle, storage.StatusError, storage.StatusInterrupted} {
		t.Run(status, func(t *testing.T) {
			_, _, store, session := newPendingModelThread(t)
			stagePick(t, store, session.ID)
			if err := store.FinishSessionTurn(session.ID, status, "", time.Now(), nil); err != nil {
				t.Fatal(err)
			}
			finished, err := store.LoadSession(session.ID)
			if err != nil || finished.Status != status || finished.Turn != nil || finished.PendingAgent == nil || finished.PendingAgent.Model != "picked" {
				t.Fatalf("finished = %+v, %v", finished, err)
			}
		})
	}
}

func TestNextTurnRunsOnPendingModel(t *testing.T) {
	for name, queueBeforeFinish := range map[string]bool{
		"pick while running then stop then send": false,
		"queued input admitted after finish":     true,
	} {
		t.Run(name, func(t *testing.T) {
			srv, _, store, session := newPendingModelThread(t)
			stagePick(t, store, session.ID)
			queue := func() {
				if err := store.QueueTurn(storage.TurnDelivery{SessionID: session.ID, Message: storage.QueuedMessage{ID: "next", Text: "continue"}}); err != nil {
					t.Fatal(err)
				}
			}
			if queueBeforeFinish {
				queue()
			}
			if err := store.FinishSessionTurn(session.ID, storage.StatusIdle, "", time.Now(), nil); err != nil {
				t.Fatal(err)
			}
			if !queueBeforeFinish {
				queue()
			}
			claimedSession, prompt, claimed, err := srv.claimNextTurn(session.ID)
			if err != nil || !claimed || prompt == nil {
				t.Fatalf("claim = %+v %v %v", prompt, claimed, err)
			}
			current, err := store.LoadSession(session.ID)
			if err != nil || current.RuntimeRef.Agent != "claude" || current.Model != "picked" || current.PendingAgent != nil || current.Status != storage.StatusRunning {
				t.Fatalf("thread after claim = %+v, %v", current, err)
			}
			if claimedSession.RuntimeRef.Agent != "claude" {
				t.Fatalf("claimed session ran on %q", claimedSession.RuntimeRef.Agent)
			}
		})
	}
}

func TestFailedPendingModelCommitKeepsItPendingAndHoldsTheTurn(t *testing.T) {
	srv, manager, store, session := newPendingModelThread(t)
	stagePick(t, store, session.ID)
	if err := store.FinishSessionTurn(session.ID, storage.StatusIdle, "", time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	if err := store.QueueTurn(storage.TurnDelivery{SessionID: session.ID, Message: storage.QueuedMessage{ID: "next", Text: "continue"}}); err != nil {
		t.Fatal(err)
	}
	manager.commitErr = errors.New("model server is down")
	if _, _, claimed, err := srv.claimNextTurn(session.ID); err == nil || claimed {
		t.Fatalf("claim = %v, %v; want the commit error", claimed, err)
	}
	current, err := store.LoadSession(session.ID)
	if err != nil || current.Status != storage.StatusIdle || current.PendingAgent == nil || current.RuntimeRef.Agent != "codex" || len(current.QueuedMessages) != 1 {
		t.Fatalf("thread after failed commit = %+v, %v", current, err)
	}
}
