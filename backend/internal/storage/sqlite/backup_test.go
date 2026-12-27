package sqlite

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

// oldData creates a root at the newest real schema holding one session, one
// jazmem database and the secrets key.
func oldData(t *testing.T) (root, sessionID string) {
	t.Helper()
	root = t.TempDir()
	store, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	session, err := store.CreateSession(storage.CreateSession{Slug: "kept"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	execSQL(t, filepath.Join(root, "jazmem.sqlite"), `PRAGMA journal_mode=WAL; CREATE TABLE memo(x); INSERT INTO memo VALUES (7)`)
	return root, session.ID
}

func execSQL(t *testing.T, path, query string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(query); err != nil {
		t.Fatal(err)
	}
}

func queryInt(t *testing.T, path, query string) (n int64) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.QueryRow(query).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

const versionQuery = `SELECT max(version_id) FROM goose_db_version`

// addMigrations appends test-only migrations after the newest real one and
// returns the version of the newest real one.
func addMigrations(t *testing.T, up ...string) int64 {
	t.Helper()
	real := migrationFS
	all := fstest.MapFS{}
	names, err := fs.Glob(real, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		data, err := fs.ReadFile(real, name)
		if err != nil {
			t.Fatal(err)
		}
		all[name] = &fstest.MapFile{Data: data}
	}
	last := int64(len(names))
	for i, stmt := range up {
		all[fmt.Sprintf("%04d_test.sql", last+int64(i)+1)] = &fstest.MapFile{Data: []byte("-- +goose Up\n" + stmt + ";\n")}
	}
	migrationFS = all
	t.Cleanup(func() { migrationFS = real })
	return last
}

func latestBackup(t *testing.T, root string) (latest map[string]any) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "backups", "db", "latest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &latest); err != nil {
		t.Fatal(err)
	}
	return latest
}

func openNew(t *testing.T, root string) {
	t.Helper()
	store, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
}

func dirNames(t *testing.T, dir string) (names []string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestUpgradeBacksUpDataBeforeMigrating(t *testing.T) {
	root, sessionID := oldData(t)
	from := addMigrations(t, "CREATE TABLE added_by_upgrade(x)")
	openNew(t, root)

	latest := latestBackup(t, root)
	keys := slices.Sorted(maps.Keys(latest))
	if !slices.Equal(keys, []string{"created_at", "dir", "from_version", "to_version"}) {
		t.Fatalf("latest.json keys = %v", keys)
	}
	dir := latest["dir"].(string)
	if !filepath.IsAbs(dir) || latest["from_version"] != float64(from) || latest["to_version"] != float64(from+1) {
		t.Fatalf("latest.json = %v", latest)
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("backup dir mode: %v, %v", info, err)
	}
	var manifest struct {
		Files []struct {
			Name   string
			Size   int64
			SHA256 string
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range manifest.Files {
		names = append(names, f.Name)
		content, err := os.ReadFile(filepath.Join(dir, f.Name))
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(content)
		if int64(len(content)) != f.Size || hex.EncodeToString(sum[:]) != f.SHA256 {
			t.Fatalf("manifest entry %+v does not match the file", f)
		}
		if info, _ := os.Stat(filepath.Join(dir, f.Name)); info.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode = %v", f.Name, info.Mode())
		}
	}
	if !slices.Equal(names, []string{"jaz.sqlite", "jazmem.sqlite", "secrets.key"}) {
		t.Fatalf("files = %v", names)
	}
	copied := filepath.Join(dir, "jaz.sqlite")
	if queryInt(t, copied, versionQuery) != from ||
		queryInt(t, copied, `SELECT count(*) FROM threads WHERE id = '`+sessionID+`'`) != 1 ||
		queryInt(t, filepath.Join(dir, "jazmem.sqlite"), `SELECT x FROM memo`) != 7 {
		t.Fatal("backup does not hold the pre-upgrade data")
	}
	if queryInt(t, filepath.Join(root, "jaz.sqlite"), versionQuery) != from+1 {
		t.Fatal("database was not upgraded")
	}
	for _, name := range dirNames(t, filepath.Join(root, "backups", "db")) {
		if name != "latest.json" && name != filepath.Base(dir) {
			t.Fatalf("left behind %q", name)
		}
	}
}

func TestBackupOnlyWhenOldDataWillBeMigrated(t *testing.T) {
	root, _ := oldData(t)
	openNew(t, root)
	if names := dirNames(t, filepath.Join(root, "backups")); names != nil {
		t.Fatalf("backup without pending migrations: %v", names)
	}
}

func TestBackupWithoutRoomDoesNotMigrate(t *testing.T) {
	root, _ := oldData(t)
	from := addMigrations(t, "CREATE TABLE added_by_upgrade(x)")
	free := freeSpace
	freeSpace = func(string) (uint64, error) { return 1000, nil }
	t.Cleanup(func() { freeSpace = free })
	before, err := os.ReadFile(filepath.Join(root, "jaz.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	store, err := New(root)
	if err == nil {
		store.Close()
		t.Fatal("opened without room for a backup")
	}
	if !strings.Contains(err.Error(), "disk space") || !strings.Contains(err.Error(), "1000 bytes") {
		t.Fatalf("error = %v", err)
	}
	after, _ := os.ReadFile(filepath.Join(root, "jaz.sqlite"))
	if string(before) != string(after) || queryInt(t, filepath.Join(root, "jaz.sqlite"), versionQuery) != from {
		t.Fatal("database was changed")
	}
}

func TestFailedBackupDoesNotMigrate(t *testing.T) {
	root, _ := oldData(t)
	from := addMigrations(t, "CREATE TABLE added_by_upgrade(x)")
	if err := os.WriteFile(filepath.Join(root, "jazmem.sqlite"), []byte("not a database, long enough to be read as one"), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := New(root)
	if err == nil {
		store.Close()
		t.Fatal("opened although jazmem could not be backed up")
	}
	if queryInt(t, filepath.Join(root, "jaz.sqlite"), versionQuery) != from {
		t.Fatal("database was migrated")
	}
	if names := dirNames(t, filepath.Join(root, "backups", "db")); len(names) != 0 {
		t.Fatalf("half backup left: %v", names)
	}
}

func TestOnlyNewestThreeBackupsAreKept(t *testing.T) {
	root, _ := oldData(t)
	mine := filepath.Join(root, "backups", "db", "my-own-copy")
	if err := os.MkdirAll(mine, 0o700); err != nil {
		t.Fatal(err)
	}
	var up []string
	var made []string
	real := migrationFS
	for i := range 4 {
		migrationFS = real
		up = append(up, fmt.Sprintf("CREATE TABLE added_%d(x)", i))
		addMigrations(t, up...)
		openNew(t, root)
		made = append(made, filepath.Base(latestBackup(t, root)["dir"].(string)))
	}
	want := append([]string{"latest.json", "my-own-copy"}, made[1:]...)
	got := dirNames(t, filepath.Join(root, "backups", "db"))
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("backups = %v, want %v", got, want)
	}
}

func TestUpgradeIsMarkedWhileItRuns(t *testing.T) {
	root, _ := oldData(t)
	addMigrations(t, "CREATE TABLE added_by_upgrade(x)")
	marker := filepath.Join(root, "backups", "db", ".migrating")
	interval, free := heartbeatInterval, freeSpace
	t.Cleanup(func() { heartbeatInterval, freeSpace = interval, free })
	heartbeatInterval = 10 * time.Millisecond
	var first, later time.Time
	freeSpace = func(dir string) (uint64, error) {
		read := func() time.Time {
			data, err := os.ReadFile(marker)
			if err != nil {
				t.Fatalf("no marker during the backup: %v", err)
			}
			at, err := time.Parse(time.RFC3339Nano, string(data))
			if err != nil {
				t.Fatal(err)
			}
			return at
		}
		first = read()
		time.Sleep(100 * time.Millisecond)
		later = read()
		return free(dir)
	}
	openNew(t, root)
	if !later.After(first) {
		t.Fatalf("marker not refreshed: %v then %v", first, later)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("marker left after upgrading: %v", err)
	}
	// And removed when the upgrade fails.
	addMigrations(t, "CREATE TABLE added_by_upgrade(x)", "NOT SQL")
	freeSpace = free
	if store, err := New(root); err == nil {
		store.Close()
		t.Fatal("bad migration succeeded")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("marker left after a failed upgrade: %v", err)
	}
}

func TestNewerDataIsRefusedBeforeAnyWrite(t *testing.T) {
	root, _ := oldData(t)
	path := filepath.Join(root, "jaz.sqlite")
	version := queryInt(t, path, versionQuery)
	execSQL(t, path, fmt.Sprintf(`INSERT INTO goose_db_version(version_id, is_applied) VALUES (%d, 1)`, version+5))
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	names := dirNames(t, root)
	if err := os.RemoveAll(filepath.Join(root, "sessions")); err != nil {
		t.Fatal(err)
	}
	store, err := New(root)
	if err == nil {
		store.Close()
		t.Fatal("opened data saved by a newer version")
	}
	want := fmt.Sprintf("This data was saved by a newer version of Design Insaeit Agent (data version %d, this app supports %d). Install the newer app, or restore a backup with: %s", version+5, version, restoreCommand("<id>"))
	if err.Error() != want {
		t.Fatalf("error = %q", err)
	}
	after, _ := os.ReadFile(path)
	if wal, _ := os.ReadFile(path + "-wal"); string(before) != string(after) || len(wal) != 0 {
		t.Fatal("database was written")
	}
	for _, name := range dirNames(t, root) {
		// Reading a WAL database creates its shared-memory index and empty log.
		if !slices.Contains(names, name) && name != "jaz.sqlite-shm" && name != "jaz.sqlite-wal" {
			t.Fatalf("created %q", name)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "sessions")); !os.IsNotExist(err) {
		t.Fatalf("sessions folder was made again: %v", err)
	}
}

func TestNewWaitsForThePreviousProcess(t *testing.T) {
	root, _ := oldData(t)
	first, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(300 * time.Millisecond)
		first.Close()
	}()
	openNew(t, root)
}

func TestNewGivesUpWhileAnotherCopyRuns(t *testing.T) {
	root, _ := oldData(t)
	first, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	wait := lockWait
	lockWait = 300 * time.Millisecond
	t.Cleanup(func() { lockWait = wait })
	start := time.Now()
	store, err := New(root)
	if err == nil {
		store.Close()
		t.Fatal("two copies opened the same data folder")
	}
	if !strings.Contains(err.Error(), "another copy is using the data folder") || time.Since(start) < lockWait {
		t.Fatalf("after %s: %v", time.Since(start), err)
	}
}

func TestFailedMigrationLeavesDataTheOldAppCanOpen(t *testing.T) {
	root, sessionID := oldData(t)
	real := migrationFS
	from := addMigrations(t, "CREATE TABLE added_by_upgrade(x); DROP TABLE threads; NOT SQL")
	store, err := New(root)
	if err == nil {
		store.Close()
		t.Fatal("bad migration succeeded")
	}
	id := filepath.Base(latestBackup(t, root)["dir"].(string))
	if !strings.Contains(err.Error(), " backup restore "+id) {
		t.Fatalf("error does not say how to restore: %v", err)
	}
	migrationFS = real
	openNew(t, root)
	path := filepath.Join(root, "jaz.sqlite")
	if queryInt(t, path, versionQuery) != from || queryInt(t, path, `SELECT count(*) FROM threads WHERE id = '`+sessionID+`'`) != 1 {
		t.Fatal("old data was changed")
	}
}

func TestRetriesKeepTheBackupFromBeforeTheFirstAttempt(t *testing.T) {
	root, _ := oldData(t)
	addMigrations(t, "CREATE TABLE first_step(x)", "NOT SQL")
	var original string
	var last error
	for i := range 6 {
		store, err := New(root)
		if last = err; err == nil {
			store.Close()
			t.Fatal("bad migration succeeded")
		}
		if i == 0 {
			original = latestBackup(t, root)["dir"].(string)
		}
	}
	if _, err := os.Stat(original); err != nil {
		t.Fatalf("original data backup was pruned: %v", err)
	}
	// A later attempt starts from partly updated data; the advice must not.
	if !strings.Contains(last.Error(), " backup restore "+filepath.Base(original)) {
		t.Fatalf("advice does not name the original data: %v", last)
	}
	if got := latestBackup(t, root)["dir"]; got != original {
		t.Fatalf("a rollback would restore partly updated data: %v, want %v", got, original)
	}
	if ids := dirNames(t, filepath.Join(root, "backups", "db")); len(ids) != 1+keepBackups+1 {
		t.Fatalf("retries are not bounded: %v", ids)
	}
}

func TestBackupHoldsWritesLeftInTheWALByACrash(t *testing.T) {
	root, _ := oldData(t)
	path := filepath.Join(root, "jaz.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA journal_mode=WAL; CREATE TABLE unflushed(x); INSERT INTO unflushed VALUES (5)`); err != nil {
		t.Fatal(err)
	}
	main, _ := os.ReadFile(path)
	wal, err := os.ReadFile(path + "-wal")
	if err != nil || len(wal) == 0 {
		t.Fatalf("no WAL: %v", err)
	}
	db.Close()
	for name, data := range map[string][]byte{path: main, path + "-wal": wal} {
		if err := os.WriteFile(name, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Remove(path + "-shm")
	addMigrations(t, "CREATE TABLE added_by_upgrade(x)")
	openNew(t, root)
	if queryInt(t, filepath.Join(latestBackup(t, root)["dir"].(string), "jaz.sqlite"), `SELECT x FROM unflushed`) != 5 {
		t.Fatal("backup misses the writes that were only in the WAL")
	}
}

func TestUnwritableBackupFolderIsExplained(t *testing.T) {
	root, _ := oldData(t)
	addMigrations(t, "CREATE TABLE added_by_upgrade(x)")
	if err := os.WriteFile(filepath.Join(root, "backups"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := New(root)
	if err == nil {
		store.Close()
		t.Fatal("migrated without a backup")
	}
	if !strings.Contains(err.Error(), "could not be backed up first") {
		t.Fatalf("error = %v", err)
	}
}
