package compare

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/storage"
	"github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

const id = "cmp-0123456789"

func repo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), make([]byte, 1<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "x"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	return dir
}

func service(t *testing.T, root string, free uint64) (*Service, *sqlite.Store) {
	t.Helper()
	store, err := sqlite.New(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	s := NewService(store, "/data")
	s.free = func(path string) (uint64, error) {
		if path != "/data" {
			return 0, nil
		}
		return free, nil
	}
	return s, store
}

var two = []Choice{{Agent: "claude", Model: "a"}, {Agent: "codex", Model: "b"}}

func TestCreateRefuses(t *testing.T) {
	dir := repo(t)
	const plenty = 100 << 30
	for _, test := range []struct {
		name, id, dir string
		free          uint64
		choices       []Choice
		want          string
	}{
		{"bad id", "../x", dir, plenty, two, "comparison ID"},
		{"one model", id, dir, plenty, two[:1], "2 or 3"},
		{"four models", id, dir, plenty, append(append([]Choice{}, two...), Choice{Agent: "x"}, Choice{Agent: "y"}), "2 or 3"},
		{"same pair", id, dir, plenty, []Choice{two[0], {Agent: "claude", Model: "a", ReasoningEffort: "high"}}, "different"},
		{"relative folder", id, "sub", plenty, two, "folder"},
		{"not a repository", id, t.TempDir(), plenty, two, "Git repository"},
		{"disk", id, dir, 5<<30 + 1<<20, two, "Comparing 2 models needs 5.0 GB free"},
	} {
		s, _ := service(t, t.TempDir(), test.free)
		_, err := s.Create(context.Background(), test.id, "do it", test.dir, test.choices)
		if !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: %v", test.name, err)
		}
		if list, _ := s.List(""); len(list) != 0 {
			t.Errorf("%s: saved a record", test.name)
		}
	}
}

func TestRecordSurvivesRestartAndMarksDeletedThreads(t *testing.T) {
	root := t.TempDir()
	s, store := service(t, root, 100<<30)
	created, err := s.Create(context.Background(), id, strings.Repeat("é", 500), repo(t), two)
	if err != nil {
		t.Fatal(err)
	}
	if len([]rune(created.Prompt)) != 200 || created.CreatedAt.IsZero() {
		t.Fatalf("record %+v", created)
	}
	thread, err := store.CreateSession(storage.CreateSession{Title: "one"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetChoice(id, 0, "no-such-thread", ""); !errors.Is(err, ErrRefused) {
		t.Fatalf("unknown thread: %v", err)
	}
	if _, err := s.SetChoice(id, 1, "", "paid API use is off"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetChoice(id, 0, thread.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Keep(id, "other"); !errors.Is(err, ErrRefused) {
		t.Fatalf("kept a foreign thread: %v", err)
	}
	if _, err := s.Keep(id, thread.ID); err != nil {
		t.Fatal(err)
	}
	_ = store.Close()

	s, store = service(t, root, 0)
	// Asking again for the same comparison returns it without new checks.
	got, err := s.Create(context.Background(), id, "again", "", two)
	if err != nil || got.Choices[0].ThreadID != thread.ID || got.Choices[1].Error != "paid API use is off" || got.KeptThreadID != thread.ID {
		t.Fatalf("after restart %+v %v", got, err)
	}
	if list, _ := s.List(thread.ID); len(list) != 1 {
		t.Fatalf("by thread %+v", list)
	}
	if list, _ := s.List("nope"); len(list) != 0 {
		t.Fatalf("by other thread %+v", list)
	}
	if err := store.DeleteThread(thread.ID); err != nil {
		t.Fatal(err)
	}
	if got, err = s.Get(id); err != nil || !got.Choices[0].Deleted || got.Choices[1].Deleted {
		t.Fatalf("deleted %+v %v", got, err)
	}
	if _, err := s.Get("cmp-9999999999"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}
