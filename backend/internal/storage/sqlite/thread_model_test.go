package sqlite

import (
	"context"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/storage"
	"github.com/gluonfield/jaz/protocol/turnengine"
)

func TestPendingThreadModelSurvivesRestartAndWaitsForTheNextTurn(t *testing.T) {
	for _, status := range []string{storage.StatusIdle, storage.StatusError, storage.StatusInterrupted} {
		t.Run(status, func(t *testing.T) {
			root := t.TempDir()
			store, err := New(root)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = store.Close() })
			session, err := store.CreateSession(storage.CreateSession{Slug: "switch", Runtime: storage.RuntimeACP, RuntimeRef: &storage.RuntimeRef{Type: storage.RuntimeACP, Agent: "codex"}, Model: "original"})
			if err != nil {
				t.Fatal(err)
			}
			if err := store.StartSessionTurn(session.ID, storage.Turn{ID: "current"}); err != nil {
				t.Fatal(err)
			}
			if err := store.QueueTurn(storage.TurnDelivery{SessionID: session.ID, Message: storage.QueuedMessage{ID: "next", Text: "Preserve the workflow"}}); err != nil {
				t.Fatal(err)
			}
			for _, model := range []string{"first-pick", "last-pick"} {
				if err := store.StageThreadModel(context.Background(), session.ID, storage.AgentSelection{Agent: "claude", Model: model, ModelProvider: "anthropic", ReasoningEffort: "high"}); err != nil {
					t.Fatal(err)
				}
			}
			if err := store.Close(); err != nil {
				t.Fatal(err)
			}
			store, err = New(root)
			if err != nil {
				t.Fatal(err)
			}
			active, err := store.LoadSession(session.ID)
			if err != nil || active.Model != "original" || active.RuntimeRef.Agent != "codex" || active.Turn == nil || active.PendingAgent == nil || active.PendingAgent.Model != "last-pick" {
				t.Fatalf("recovered selection = %+v, %v", active, err)
			}
			if err := store.StartSessionTurn(session.ID, storage.Turn{ID: active.Turn.ID}); err != nil {
				t.Fatal(err)
			}
			for _, mode := range []turnengine.Mode{turnengine.SendMode, turnengine.SteerMode, turnengine.ImmediateMode} {
				decision, err := store.DecideTurn(session.ID, storage.TurnInput{Command: turnengine.Command{Mode: mode}, CanSteer: true})
				if err != nil || decision.Action != turnengine.Enqueue {
					t.Fatalf("%s admission = %v, %v", mode, decision.Action, err)
				}
			}
			if err := store.FinishSessionTurn(session.ID, status, "", time.Now(), nil); err != nil {
				t.Fatal(err)
			}
			finished, err := store.LoadSession(session.ID)
			if err != nil || finished.Turn != nil || finished.Status != status || finished.RuntimeRef.Agent != "codex" || finished.Model != "original" || finished.PendingAgent == nil || finished.PendingAgent.Model != "last-pick" {
				t.Fatalf("finished thread = %+v, %v", finished, err)
			}
			if status == storage.StatusInterrupted {
				return
			}
			if _, err := store.SwitchSessionAgent(context.Background(), session.ID, *finished.PendingAgent); err != nil {
				t.Fatal(err)
			}
			switched, err := store.LoadSession(session.ID)
			if err != nil || switched.PendingAgent != nil || switched.RuntimeRef.Agent != "claude" || switched.RuntimeRef.SessionID != "" || switched.Model != "last-pick" || switched.ModelProvider != "anthropic" || switched.ReasoningEffort != "high" {
				t.Fatalf("committed selection = %+v, %v", switched, err)
			}
			if len(switched.QueuedMessages) != 1 || switched.QueuedMessages[0].Text != "Preserve the workflow" {
				t.Fatalf("queue changed: %+v", switched.QueuedMessages)
			}
		})
	}
}

func TestClearPendingThreadModelDropsTheSelection(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	session, err := store.CreateSession(storage.CreateSession{Slug: "clear", Runtime: storage.RuntimeACP, RuntimeRef: &storage.RuntimeRef{Type: storage.RuntimeACP, Agent: "codex"}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := store.StageThreadModel(ctx, session.ID, storage.AgentSelection{Agent: "claude", Model: "opus"}); err != nil {
		t.Fatal(err)
	}
	// Saving the thread from a stale copy must not touch the selection.
	if err := store.SaveSession(session); err != nil {
		t.Fatal(err)
	}
	if staged, err := store.LoadSession(session.ID); err != nil || staged.PendingAgent == nil || staged.PendingAgent.Model != "opus" {
		t.Fatalf("staged = %+v, %v", staged, err)
	}
	if err := store.ClearPendingThreadModel(ctx, session.ID); err != nil {
		t.Fatal(err)
	}
	if cleared, err := store.LoadSession(session.ID); err != nil || cleared.PendingAgent != nil {
		t.Fatalf("cleared = %+v, %v", cleared, err)
	}
}
