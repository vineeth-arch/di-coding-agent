package sqlite

import (
	"context"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/storage"
	"github.com/gluonfield/jaz/protocol/turnengine"
)

func TestPendingThreadModelSurvivesRestartAndPrecedesQueuedInput(t *testing.T) {
	for _, status := range []string{storage.StatusIdle, storage.StatusError} {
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
			if err != nil || active.Model != "original" || active.RuntimeRef.Agent != "codex" || active.Turn == nil || active.Turn.NextAgent == nil || active.Turn.NextAgent.Model != "last-pick" {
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
			if err != nil || finished.Turn != nil || finished.RuntimeRef.Agent != "claude" || finished.RuntimeRef.SessionID != "" || finished.Model != "last-pick" || finished.ModelProvider != "anthropic" || finished.ReasoningEffort != "high" {
				t.Fatalf("committed selection = %+v, %v", finished, err)
			}
			if len(finished.QueuedMessages) != 1 || finished.QueuedMessages[0].Text != "Preserve the workflow" {
				t.Fatalf("queue changed: %+v", finished.QueuedMessages)
			}
		})
	}
}
