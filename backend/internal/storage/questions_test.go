package storage_test

import (
	"testing"

	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
	jsonstore "github.com/gluonfield/jaz/backend/internal/storage/json"
	"github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

func TestQuestionReadersKeepThreadScopeAndResolution(t *testing.T) {
	for _, kind := range []string{"sqlite", "json"} {
		t.Run(kind, func(t *testing.T) {
			var store storage.Store
			var err error
			if kind == "sqlite" {
				db, openErr := sqlite.New(t.TempDir())
				err = openErr
				if err == nil {
					t.Cleanup(func() { _ = db.Close() })
					store = db
				}
			} else {
				store, err = jsonstore.New(t.TempDir())
			}
			if err != nil {
				t.Fatal(err)
			}
			thread, err := store.CreateSession(storage.CreateSession{Slug: "questions"})
			if err != nil {
				t.Fatal(err)
			}
			other, err := store.CreateSession(storage.CreateSession{Slug: "other"})
			if err != nil {
				t.Fatal(err)
			}
			first := sessionevents.ACPPermission{ID: "first", Status: "pending", Questions: []sessionevents.ACPQuestion{{ID: "q", Question: "Choose"}}}
			second := first
			second.ID = "second"
			if err := store.AppendSessionEvents(thread.ID,
				sessionevents.Event{Type: "permission_request", Permission: &first},
				sessionevents.Event{Type: "note", Content: "Unrelated transcript payload"},
				sessionevents.Event{Type: "permission_request", Permission: &second},
				sessionevents.Event{Type: "permission_request", Permission: &sessionevents.ACPPermission{ID: "approval", Status: "pending"}},
			); err != nil {
				t.Fatal(err)
			}
			assertOpen := func(id string, want bool) {
				t.Helper()
				if got, err := store.HasOpenQuestion(id); err != nil || got != want {
					t.Fatalf("open=%v, want %v, %v", got, want, err)
				}
			}
			assertOpen(thread.ID, true)
			assertOpen(other.ID, false)
			first.Status = "selected"
			first.Answers = map[string][]string{"q": {"Chosen"}}
			second.Status = "pending"
			if err := store.AppendSessionEvents(thread.ID, sessionevents.Event{Type: "permission_response", Permission: &first}, sessionevents.Event{Type: "permission_response", Permission: &second}); err != nil {
				t.Fatal(err)
			}
			assertOpen(thread.ID, true)
			second.Status = "cancelled"
			second.Origin = "user_input"
			if err := store.AppendSessionEvents(thread.ID, sessionevents.Event{Type: "permission_response", Permission: &second}); err != nil {
				t.Fatal(err)
			}
			assertOpen(thread.ID, false)
			events, err := store.LoadSessionQuestionEvents(thread.ID)
			if err != nil || len(events) != 6 {
				t.Fatalf("permission events=%+v, %v", events, err)
			}
			questions := sessionevents.Questions(events)
			if len(questions) != 2 || questions[0].Answers["q"][0] != "Chosen" || questions[1].Origin != "user_input" {
				t.Fatalf("question projection=%+v", questions)
			}
		})
	}
}

func TestListOrphanPermissionRequestsSkipsQuestionsAndAnswered(t *testing.T) {
	for _, kind := range []string{"sqlite", "json"} {
		t.Run(kind, func(t *testing.T) {
			var store storage.Store
			var err error
			if kind == "sqlite" {
				db, openErr := sqlite.New(t.TempDir())
				err = openErr
				if err == nil {
					t.Cleanup(func() { _ = db.Close() })
					store = db
				}
			} else {
				store, err = jsonstore.New(t.TempDir())
			}
			if err != nil {
				t.Fatal(err)
			}
			thread, err := store.CreateSession(storage.CreateSession{Slug: "orphans"})
			if err != nil {
				t.Fatal(err)
			}
			request := func(id string) sessionevents.Event {
				return sessionevents.Event{Type: "permission_request", Permission: &sessionevents.ACPPermission{ID: id, Status: "pending"}}
			}
			question := request("q")
			question.Permission.Questions = []sessionevents.ACPQuestion{{ID: "q", Question: "Choose"}}
			answered := request("c")
			response := sessionevents.Event{Type: "permission_response", Permission: &sessionevents.ACPPermission{ID: "c", Status: "cancelled"}}
			if err := store.AppendSessionEvents(thread.ID, request("a"), request("b"), question, answered, response); err != nil {
				t.Fatal(err)
			}
			orphans, err := store.ListOrphanPermissionRequests()
			if err != nil || len(orphans) != 2 {
				t.Fatalf("orphans=%+v, %v", orphans, err)
			}
			if orphans[0].SessionID != thread.ID || orphans[0].Permission.ID != "a" || orphans[1].Permission.ID != "b" {
				t.Fatalf("orphans=%+v", orphans)
			}
		})
	}
}
