package acp

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/storage"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func checkpointStoreAndThread(t *testing.T) (*sqlitestore.Store, storage.Session) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	session, err := store.CreateSession(storage.CreateSession{Slug: "cp", Runtime: storage.RuntimeACP})
	if err != nil {
		t.Fatal(err)
	}
	return store, session
}

func readFile(path string) string {
	b, _ := os.ReadFile(path)
	return string(b)
}

func TestCheckpointRestoreRevertsEditsAndDeletesNewFiles(t *testing.T) {
	store, session := checkpointStoreAndThread(t)
	cwd := t.TempDir()
	writeFile(t, filepath.Join(cwd, "a.txt"), "one")
	writeFile(t, filepath.Join(cwd, "gone.txt"), "deleted later")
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
	os.Remove(filepath.Join(cwd, "gone.txt"))
	writeFile(t, filepath.Join(cwd, "ignored.log"), "changed")
	res, err := RestoreCheckpointFiles(ctx, store, session.ID, cwd, cps[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if readFile(filepath.Join(cwd, "a.txt")) != "one" || readFile(filepath.Join(cwd, "gone.txt")) != "deleted later" {
		t.Fatal("tracked files not restored")
	}
	if _, err := os.Stat(filepath.Join(cwd, "b.txt")); !os.IsNotExist(err) {
		t.Fatalf("b.txt survived restore: %v", err)
	}
	if readFile(filepath.Join(cwd, "ignored.log")) != "changed" {
		t.Fatal("ignored file was touched")
	}
	if !slices.Equal(res.Deleted, []string{"b.txt"}) || !slices.Equal(res.Restored, []string{"a.txt", "gone.txt"}) {
		t.Fatalf("result = %+v", res)
	}

	// The rewind itself is undoable through its pre-rewind checkpoint.
	cps, _ = store.ListThreadCheckpoints(session.ID)
	pre := cps[len(cps)-1]
	if pre.MessageID != "pre-rewind:"+cps[0].ID {
		t.Fatalf("pre-rewind row = %+v", pre)
	}
	if _, err := RestoreCheckpointFiles(ctx, store, session.ID, cwd, pre.ID); err != nil {
		t.Fatal(err)
	}
	if readFile(filepath.Join(cwd, "a.txt")) != "two" || readFile(filepath.Join(cwd, "b.txt")) != "new" {
		t.Fatal("undo did not bring the rewound edits back")
	}
}

func TestRestoreFailureLeavesTreeAsItWas(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	store, session := checkpointStoreAndThread(t)
	cwd := t.TempDir()
	sub := filepath.Join(cwd, "sub")
	os.MkdirAll(sub, 0o755)
	writeFile(t, filepath.Join(sub, "s.txt"), "original")
	ctx := context.Background()
	if err := TakeCheckpoint(ctx, store, session.ID, cwd, "m1"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(sub, "s.txt"), "edited")
	writeFile(t, filepath.Join(cwd, "n.txt"), "new")
	// Git cannot replace s.txt in a read-only directory, so the restore fails.
	os.Chmod(sub, 0o500)
	t.Cleanup(func() { os.Chmod(sub, 0o755) })
	cps, _ := store.ListThreadCheckpoints(session.ID)
	if _, err := RestoreCheckpointFiles(ctx, store, session.ID, cwd, cps[0].ID); err == nil {
		t.Fatal("expected failure")
	}
	if readFile(filepath.Join(sub, "s.txt")) != "edited" || readFile(filepath.Join(cwd, "n.txt")) != "new" {
		t.Fatal("failed rewind changed files")
	}
}

func TestRewindRefusesCheckpointsOlderThanASkippedSnapshot(t *testing.T) {
	store, session := checkpointStoreAndThread(t)
	cwd := t.TempDir()
	writeFile(t, filepath.Join(cwd, "a.txt"), "one")
	ctx := context.Background()
	if err := TakeCheckpoint(ctx, store, session.ID, cwd, "m1"); err != nil {
		t.Fatal(err)
	}
	big, err := os.Create(filepath.Join(cwd, "big.bin"))
	if err != nil {
		t.Fatal(err)
	}
	big.Truncate(maxCheckpointBytes + 1) // sparse
	big.Close()
	if err := TakeCheckpoint(ctx, store, session.ID, cwd, "m2"); err != nil {
		t.Fatalf("oversize tree should be skipped, got %v", err)
	}
	cps, _ := store.ListThreadCheckpoints(session.ID)
	if len(cps) != 2 || cps[1].CommitSHA != "" {
		t.Fatalf("checkpoints = %+v", cps)
	}
	for _, c := range cps {
		if _, err := RestoreCheckpointFiles(ctx, store, session.ID, cwd, c.ID); !errors.Is(err, ErrCheckpointUnusable) {
			t.Fatalf("restore %s = %v", c.MessageID, err)
		}
	}
}

func TestShadowGitIgnoresInheritedGitEnv(t *testing.T) {
	store, session := checkpointStoreAndThread(t)
	cwd := t.TempDir()
	writeFile(t, filepath.Join(cwd, "a.txt"), "one")
	planted := filepath.Join(t.TempDir(), "planted-index")
	t.Setenv("GIT_INDEX_FILE", planted)
	t.Setenv("GIT_DIR", t.TempDir())
	t.Setenv("GIT_WORK_TREE", t.TempDir())
	if err := TakeCheckpoint(context.Background(), store, session.ID, cwd, "m1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(planted); !os.IsNotExist(err) {
		t.Fatalf("planted GIT_INDEX_FILE was used: %v", err)
	}
	if cps, _ := store.ListThreadCheckpoints(session.ID); len(cps) != 1 || cps[0].CommitSHA == "" {
		t.Fatalf("checkpoints = %+v", cps)
	}
}

func TestCheckpointRefusesUnsafeCwdAndThreadID(t *testing.T) {
	store, session := checkpointStoreAndThread(t)
	home, _ := os.UserHomeDir()
	for _, cwd := range []string{"/", home, filepath.Dir(store.CheckpointsRoot())} {
		if err := TakeCheckpoint(context.Background(), store, session.ID, cwd, "m"); err == nil {
			t.Fatalf("cwd %q accepted", cwd)
		}
	}
	if err := TakeCheckpoint(context.Background(), store, "../evil", t.TempDir(), "m"); err == nil {
		t.Fatal("path-like thread id accepted")
	}
}

func TestDeleteThreadCheckpointsRemovesShadowRepo(t *testing.T) {
	store, session := checkpointStoreAndThread(t)
	cwd := t.TempDir()
	writeFile(t, filepath.Join(cwd, "a.txt"), "one")
	if err := TakeCheckpoint(context.Background(), store, session.ID, cwd, "m"); err != nil {
		t.Fatal(err)
	}
	gitDir := filepath.Join(store.CheckpointsRoot(), session.ID+".git")
	if _, err := os.Stat(gitDir); err != nil {
		t.Fatal(err)
	}
	if err := DeleteThreadCheckpoints(store, session.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(gitDir); !os.IsNotExist(err) {
		t.Fatalf("shadow repo remains: %v", err)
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

func TestCheckpointGivesUpOnAHungGitAndRecovers(t *testing.T) {
	store, session := checkpointStoreAndThread(t)
	cwd := t.TempDir()
	writeFile(t, filepath.Join(cwd, "a.txt"), "one")
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	timeout, path := checkpointGitTimeout, os.Getenv("PATH")
	t.Cleanup(func() { checkpointGitTimeout = timeout })
	checkpointGitTimeout = time.Second
	// "add" takes the index lock and then hangs, leaving a child holding the
	// output pipes, as a stuck filter or network filesystem would.
	bin := t.TempDir()
	script := "#!/bin/sh\ncase \" $* \" in *' add '*) : > \"$GIT_DIR/index.lock\"; sleep 20 ;; esac\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+path)
	start := time.Now()
	if err := TakeCheckpoint(context.Background(), store, session.ID, cwd, "m1"); err == nil {
		t.Fatal("hung git reported success")
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Fatalf("blocked for %s", took)
	}
	cps, err := store.ListThreadCheckpoints(session.ID)
	if err != nil || len(cps) != 1 || cps[0].CommitSHA != "" {
		t.Fatalf("checkpoints = %+v, %v", cps, err)
	}
	t.Setenv("PATH", path)
	if err := TakeCheckpoint(context.Background(), store, session.ID, cwd, "m2"); err != nil {
		t.Fatalf("later checkpoints stay broken: %v", err)
	}
}
