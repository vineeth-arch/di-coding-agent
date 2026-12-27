package acp

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/storage"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCheckpointRestoreRevertsEditsAndDeletesNewFiles(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	session, err := store.CreateSession(storage.CreateSession{Slug: "cp", Runtime: storage.RuntimeACP})
	if err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir()
	writeFile(t, filepath.Join(cwd, "a.txt"), "one")
	writeFile(t, filepath.Join(cwd, ".gitignore"), "ignored.log\n")
	writeFile(t, filepath.Join(cwd, "ignored.log"), "keep")
	ctx := context.Background()
	if err := TakeCheckpoint(ctx, store, session.ID, cwd, "m1"); err != nil {
		t.Fatal(err)
	}
	cps, err := store.ListThreadCheckpoints(session.ID)
	if err != nil || len(cps) != 1 || cps[0].MessageID != "m1" || cps[0].CommitSHA == "" {
		t.Fatalf("checkpoints = %+v, %v", cps, err)
	}
	writeFile(t, filepath.Join(cwd, "a.txt"), "two")
	writeFile(t, filepath.Join(cwd, "b.txt"), "new")
	writeFile(t, filepath.Join(cwd, "ignored.log"), "changed")
	if err := RestoreCheckpointFiles(ctx, store, session.ID, cwd, cps[0].CommitSHA); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(cwd, "a.txt")); string(got) != "one" {
		t.Fatalf("a.txt = %q", got)
	}
	if _, err := os.Stat(filepath.Join(cwd, "b.txt")); !os.IsNotExist(err) {
		t.Fatalf("b.txt survived restore: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(cwd, "ignored.log")); string(got) != "changed" {
		t.Fatalf("ignored file was touched: %q", got)
	}
}

func TestCheckpointsPruneToFifty(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	session, err := store.CreateSession(storage.CreateSession{Slug: "cp", Runtime: storage.RuntimeACP})
	if err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir()
	writeFile(t, filepath.Join(cwd, "a.txt"), "x")
	for i := 0; i < keepCheckpoints+2; i++ {
		if err := TakeCheckpoint(context.Background(), store, session.ID, cwd, "m"); err != nil {
			t.Fatal(err)
		}
	}
	if cps, _ := store.ListThreadCheckpoints(session.ID); len(cps) != keepCheckpoints {
		t.Fatalf("kept %d checkpoints", len(cps))
	}
}

func TestPureModeLaunchFollowsThreadFlag(t *testing.T) {
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	session, err := store.CreateSession(storage.CreateSession{Slug: "pure", Runtime: storage.RuntimeACP})
	if err != nil {
		t.Fatal(err)
	}
	if prompt, tools := pureModeLaunch(store, session.ID); prompt || tools {
		t.Fatal("pure mode should default off")
	}
	if err := store.SetThreadPureMode(session.ID, true); err != nil {
		t.Fatal(err)
	}
	if prompt, tools := pureModeLaunch(store, session.ID); !prompt || !tools {
		t.Fatalf("pure mode on = %v %v", prompt, tools)
	}
}

func TestForkMetaShape(t *testing.T) {
	fork := ForkMeta("msg-1")["jetbrains"].(map[string]any)["air"].(map[string]any)["fork"].(map[string]any)
	if fork["version"] != 1 || fork["messageId"] != "msg-1" {
		t.Fatalf("fork = %v", fork)
	}
}
