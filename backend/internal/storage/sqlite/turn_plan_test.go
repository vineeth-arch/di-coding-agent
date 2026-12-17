package sqlite

import (
	"testing"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

func TestClearTurnPlanKeepsTheRestOfTheTurn(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	session, err := store.CreateSession(storage.CreateSession{Slug: "plan"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StartSessionTurn(session.ID, storage.Turn{ID: "turn", PlanRequested: true, GoalRequested: true}); err != nil {
		t.Fatal(err)
	}
	if err := store.ClearTurnPlan(session.ID); err != nil {
		t.Fatal(err)
	}
	got, err := store.LoadSession(session.ID)
	if err != nil || got.Turn == nil || got.Turn.PlanRequested || !got.Turn.GoalRequested || got.Turn.ID != "turn" {
		t.Fatalf("turn after clear = %#v, %v", got.Turn, err)
	}
}
