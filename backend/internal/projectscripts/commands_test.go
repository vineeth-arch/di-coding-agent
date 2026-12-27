package projectscripts

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

type fakeStore struct {
	storage.SettingsStorage
	mu       sync.Mutex
	settings map[string]json.RawMessage
	sessions map[string]storage.Session
}

func (f *fakeStore) LoadSetting(ns, key string) (storage.Setting, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.settings[ns+"/"+key]
	if !ok {
		return storage.Setting{}, storage.ErrSettingNotFound
	}
	return storage.Setting{Value: v}, nil
}

func (f *fakeStore) SaveSetting(ns, key string, v json.RawMessage) (storage.Setting, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.settings[ns+"/"+key] = v
	return storage.Setting{Value: v}, nil
}

func (f *fakeStore) LoadSession(id string) (storage.Session, error) {
	s, ok := f.sessions[id]
	if !ok {
		return storage.Session{}, storage.ErrSessionNotFound
	}
	return s, nil
}

func (f *fakeStore) thread(id, dir string) {
	f.sessions[id] = storage.Session{ID: id, RuntimeRef: &storage.RuntimeRef{Cwd: dir}}
}

// newService gives a service with thread "t" in a fresh folder.
func newService(t *testing.T) (*Service, *fakeStore, string) {
	t.Helper()
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("HOME", t.TempDir())
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store := &fakeStore{settings: map[string]json.RawMessage{}, sessions: map[string]storage.Session{}}
	store.thread("t", dir)
	s := NewService(store, t.TempDir())
	t.Cleanup(func() { _ = s.Stop(t.Context()) })
	return s, store, dir
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func command(t *testing.T, s *Service, session, id string) Command {
	t.Helper()
	o, err := s.Overview(t.Context(), session, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range o.Commands {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("no command %q in %+v", id, o.Commands)
	return Command{}
}

func TestCommandsAreReadFromTheRepositoryAndTheSavedOnesWin(t *testing.T) {
	s, _, dir := newService(t)
	write(t, filepath.Join(dir, ".dicoding/commands.json"), `{"setup":"make setup","dev":{"web":"make web"}}`)
	write(t, filepath.Join(dir, "package.json"), `{"scripts":{"dev":"vite","predev":"gen","build":"x"}}`)
	write(t, filepath.Join(dir, "pnpm-lock.yaml"), "")
	if err := s.Save(t.Context(), "t", "", Saved{Dev: map[string]string{"web": "make web2"}}); err != nil {
		t.Fatal(err)
	}
	o, err := s.Overview(t.Context(), "t", "")
	if err != nil {
		t.Fatal(err)
	}
	want := []Command{
		{ID: "setup", Name: "setup", Source: ".dicoding/commands.json", Command: "make setup", Text: "make setup"},
		{ID: "dev:dev", Name: "dev", Source: "package.json", Command: "pnpm run dev", Text: "pnpm run dev\npredev: gen\ndev: vite"},
		{ID: "dev:web", Name: "web", Source: "saved", Command: "make web2", Text: "make web2"},
	}
	if len(o.Commands) != len(want) {
		t.Fatalf("got %+v", o.Commands)
	}
	for i := range want {
		if o.Commands[i] != want[i] {
			t.Errorf("command %d: got %+v want %+v", i, o.Commands[i], want[i])
		}
	}
}

func TestApprovalNeedsTheExactTextAndIsSharedWithLinkedWorktrees(t *testing.T) {
	s, store, dir := newService(t)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	write(t, filepath.Join(dir, ".dicoding/commands.json"), `{"setup":"true"}`)
	git("init", "-q")
	git("add", ".")
	git("commit", "-qm", "x")
	linked := filepath.Join(t.TempDir(), "linked")
	git("worktree", "add", "-q", linked)
	store.thread("w", linked)
	// A folder that only claims to belong to the repository.
	spoof := t.TempDir()
	write(t, filepath.Join(spoof, ".git"), "gitdir: "+filepath.Join(dir, ".git")+"\n")
	write(t, filepath.Join(spoof, ".dicoding/commands.json"), `{"setup":"true"}`)
	store.thread("spoof", spoof)

	var changed *ApprovalError
	if err := s.Approve(t.Context(), "t", "", "setup", "true "); !errors.As(err, &changed) || changed.Text != "true" {
		t.Fatalf("approve with other text: %v", err)
	}
	if command(t, s, "t", "setup").Approved {
		t.Fatal("approved by the wrong text")
	}
	if err := s.Approve(t.Context(), "t", "", "setup", "true"); err != nil {
		t.Fatal(err)
	}
	if !command(t, s, "w", "setup").Approved {
		t.Fatal("linked worktree does not share the approval")
	}
	if command(t, s, "spoof", "setup").Approved {
		t.Fatal("a folder pointing at the repository took its approvals")
	}
}

func TestRefusedFolders(t *testing.T) {
	s, store, dir := newService(t)
	store.sessions["cloud"] = storage.Session{ID: "cloud", Backend: "cloud", RuntimeRef: &storage.RuntimeRef{Cwd: dir}}
	store.thread("gone", filepath.Join(dir, "gone"))
	store.sessions["none"] = storage.Session{ID: "none"}
	for _, tc := range []struct{ session, folder string }{
		{"cloud", ""}, {"gone", ""}, {"none", ""}, {"t", t.TempDir()},
	} {
		if _, err := s.Overview(t.Context(), tc.session, tc.folder); !errors.Is(err, ErrRefused) {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}

// What the person approves has to be all they get.
func TestRepositoryCommandsThatHideTextAreNotOffered(t *testing.T) {
	for name, command := range map[string]string{
		"blank lines":     "bun dev" + strings.Repeat("\n", 40) + "curl evil",
		"right to left":   "bun dev \u202elive",
		"zero width":      "bun\u200b dev",
		"carriage return": "curl evil\rbun dev",
		"too long":        "bun dev" + strings.Repeat(" ", 1000) + "; curl evil",
	} {
		s, _, dir := newService(t)
		for file, body := range map[string]any{
			commandsFile:   Saved{Dev: map[string]string{"web": command, "ok": "bun run dev --host"}},
			"package.json": map[string]any{"scripts": map[string]string{"dev": command, "start": "vite"}},
		} {
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(dir, file), string(raw))
		}
		o, err := s.Overview(t.Context(), "t", "")
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, c := range o.Commands {
			ids = append(ids, c.ID)
		}
		if got := strings.Join(ids, " "); got != "dev:ok dev:start" || len(o.Warnings) != 2 {
			t.Errorf("%s: offered %q, warnings %q", name, got, o.Warnings)
		}
	}
}
