package server

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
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

func TestContextFiles(t *testing.T) {
	home, proj := t.TempDir(), t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(filepath.Join(proj, "CLAUDE.md"), []byte("x"), 0o644))
	must(os.WriteFile(filepath.Join(proj, "AGENTS.md"), []byte("x"), 0o644))
	must(os.MkdirAll(filepath.Join(proj, ".claude", "CLAUDE.md"), 0o755)) // directory, ignored
	must(os.MkdirAll(filepath.Join(home, ".claude"), 0o755))
	must(os.WriteFile(filepath.Join(home, ".claude", "CLAUDE.md"), []byte("x"), 0o644))
	mem := filepath.Join(home, ".claude", "projects", nonAlnum.ReplaceAllString(proj, "-"), "memory")
	must(os.MkdirAll(mem, 0o755))
	must(os.WriteFile(filepath.Join(mem, "MEMORY.md"), []byte("x"), 0o644))

	got := contextFiles(home, []string{proj, proj, filepath.Join(proj, "missing"), "", "relative"}, "")
	want := []threads.ContextFile{
		{Path: filepath.Join(proj, "CLAUDE.md"), Source: "project"},
		{Path: filepath.Join(proj, "AGENTS.md"), Source: "project"},
		{Path: filepath.Join(home, ".claude", "CLAUDE.md"), Source: "user"},
		{Path: filepath.Join(mem, "MEMORY.md"), Source: "memory"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v want %+v", got, want)
	}
	if got := contextFiles(home, nil, ""); got == nil || len(got) != 1 {
		t.Fatalf("no dirs: %+v", got)
	}
	// Each agent only lists what it auto-loads.
	for _, f := range contextFiles(home, []string{proj}, "claude") {
		if filepath.Base(f.Path) == "AGENTS.md" {
			t.Fatalf("claude listed AGENTS.md: %+v", f)
		}
	}
	codex := contextFiles(home, []string{proj}, "codex")
	if len(codex) != 1 || codex[0].Path != filepath.Join(proj, "AGENTS.md") {
		t.Fatalf("codex: %+v", codex)
	}
}
