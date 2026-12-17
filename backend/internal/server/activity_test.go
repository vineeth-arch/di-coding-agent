package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
	"github.com/gluonfield/jaz/backend/internal/threads"
)

func TestSessionActivityAndMarkdown(t *testing.T) {
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	session, err := store.CreateSession(storage.CreateSession{Title: "My: thread"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AppendMessageRecords(session.ID,
		storage.Message{Role: "user", Content: "hi", FromUser: true},
		storage.Message{Role: "assistant", Content: "You've hit your usage limit"}); err != nil {
		t.Fatal(err)
	}
	s := &Server{Store: store, Events: sessionevents.New()}

	w := httptest.NewRecorder()
	s.writeSessionActivity(w, httptest.NewRequest("GET", "/", nil), session)
	var got threads.SessionActivity
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 || got.StoppedReason != "limit" {
		t.Fatalf("%d %s %v", w.Code, w.Body, err)
	}

	session.Status = storage.StatusRunning
	w = httptest.NewRecorder()
	s.writeSessionTranscriptMarkdown(w, httptest.NewRequest("GET", "/", nil), session)
	if ct := w.Header().Get("Content-Type"); ct != "text/markdown; charset=utf-8" ||
		w.Header().Get("Content-Disposition") != `inline; filename="My thread.md"` ||
		!strings.Contains(w.Body.String(), "## Assistant") || !strings.Contains(w.Body.String(), "in progress") {
		t.Fatalf("%v\n%s", w.Header(), w.Body)
	}
}
