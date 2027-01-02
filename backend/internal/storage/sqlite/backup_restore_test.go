package sqlite

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const addedSessions = `SELECT count(*) FROM threads`

// upgraded returns a root holding one session with a backup from before an
// upgrade, after which the upgraded data gained another row and a leftover WAL.
func upgraded(t *testing.T) (root, id string) {
	t.Helper()
	root, _ = oldData(t)
	real := migrationFS
	addMigrations(t, "CREATE TABLE added_by_upgrade(x)")
	openNew(t, root)
	id = filepath.Base(latestBackup(t, root)["dir"].(string))
	migrationFS = real
	path := filepath.Join(root, "jaz.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA journal_mode=WAL; CREATE TABLE later(x); INSERT INTO later VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	wal, err := os.ReadFile(path + "-wal")
	if err != nil || len(wal) == 0 {
		t.Fatalf("no WAL: %v", err)
	}
	db.Close()
	if err := os.WriteFile(path+"-wal", wal, 0o600); err != nil {
		t.Fatal(err)
	}
	return root, id
}

func TestRestoreBringsBackTheOldData(t *testing.T) {
	root, id := upgraded(t)
	execSQL(t, filepath.Join(root, "jazmem.sqlite"), `UPDATE memo SET x = 8`)
	list, err := ListBackups(root)
	if err != nil || len(list) != 1 || list[0].ID != id {
		t.Fatalf("list = %+v, %v", list, err)
	}
	saved, err := RestoreBackup(root, id)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(saved, filepath.Join(root, "backups", "db", "before-restore-")) {
		t.Fatalf("saved = %q", saved)
	}
	path := filepath.Join(root, "jaz.sqlite")
	for _, stale := range []string{path + "-wal", path + "-shm"} {
		if _, err := os.Stat(stale); !os.IsNotExist(err) {
			t.Fatalf("%s is still there: %v", stale, err)
		}
	}
	if queryInt(t, path, `SELECT count(*) FROM sqlite_master WHERE name IN ('later', 'added_by_upgrade')`) != 0 ||
		queryInt(t, path, addedSessions) != 1 ||
		queryInt(t, filepath.Join(root, "jazmem.sqlite"), `SELECT x FROM memo`) != 7 {
		t.Fatal("old data was not restored")
	}
	if queryInt(t, filepath.Join(saved, "jaz.sqlite"), `SELECT x FROM later`) != 1 ||
		queryInt(t, filepath.Join(saved, "jazmem.sqlite"), `SELECT x FROM memo`) != 8 {
		t.Fatal("the replaced data was not saved")
	}
	openNew(t, root)
}

func TestRestoreRefusesWhileTheAppRuns(t *testing.T) {
	root, id := upgraded(t)
	addMigrations(t, "CREATE TABLE added_by_upgrade(x)")
	store, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	wait := lockWait
	lockWait = 100 * time.Millisecond
	t.Cleanup(func() { lockWait = wait })
	if _, err := RestoreBackup(root, id); err == nil || !strings.Contains(err.Error(), "another copy") {
		t.Fatalf("restore while running: %v", err)
	}
}

func TestRestoreRejectsBadBackupsAndKeepsData(t *testing.T) {
	root, id := upgraded(t)
	dir := filepath.Join(root, "backups", "db", id)
	before, _ := os.ReadFile(filepath.Join(root, "jaz.sqlite"))
	for _, bad := range []string{"", "..", "../" + id, dir, "20000101T000000.000000Z"} {
		if _, err := RestoreBackup(root, bad); err == nil {
			t.Fatalf("restored %q", bad)
		}
	}
	file, err := os.OpenFile(filepath.Join(dir, "jazmem.sqlite"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	file.WriteString("x")
	file.Close()
	if _, err := RestoreBackup(root, id); err == nil || !strings.Contains(err.Error(), "jazmem.sqlite") {
		t.Fatalf("restored a damaged backup: %v", err)
	}
	if after, _ := os.ReadFile(filepath.Join(root, "jaz.sqlite")); string(before) != string(after) {
		t.Fatal("data was changed")
	}
}

func TestInterruptedRestoreFinishesOnNextStart(t *testing.T) {
	root, id := upgraded(t)
	rename := renameFile
	t.Cleanup(func() { renameFile = rename })
	renameFile = func(from, to string) error {
		if filepath.Base(to) == "jazmem.sqlite" {
			return errors.New("power cut")
		}
		return rename(from, to)
	}
	execSQL(t, filepath.Join(root, "jazmem.sqlite"), `UPDATE memo SET x = 8`)
	if _, err := RestoreBackup(root, id); err == nil {
		t.Fatal("interrupted restore reported success")
	}
	renameFile = rename
	openNew(t, root)
	if queryInt(t, filepath.Join(root, "jaz.sqlite"), `SELECT count(*) FROM sqlite_master WHERE name = 'later'`) != 0 ||
		queryInt(t, filepath.Join(root, "jazmem.sqlite"), `SELECT x FROM memo`) != 7 {
		t.Fatal("restore was not finished")
	}
}
