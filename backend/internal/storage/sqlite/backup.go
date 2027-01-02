package sqlite

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/pressly/goose/v3"
)

const (
	keepBackups    = 3
	backupIDLayout = "20060102T150405.000000Z"
	keyFile        = "secrets.key"
)

var (
	freeSpace         = diskFree
	heartbeatInterval = 5 * time.Second
	lockWait          = 20 * time.Second
	// backupFiles is everything a backup may hold.
	backupFiles = []string{"jaz.sqlite", "jazmem.sqlite", keyFile}
	renameFile  = os.Rename
	backupID    = regexp.MustCompile(`^\d{8}T\d{6}\.\d{6}Z$`)
)

type backupFile struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type backupManifest struct {
	FromVersion int64        `json:"from_version"`
	ToVersion   int64        `json:"to_version"`
	CreatedAt   string       `json:"created_at"`
	Files       []backupFile `json:"files"`
}

type upgrade struct {
	root string
	id   string
	from int64
	to   int64
	stop func()
}

func backupsDir(root string) string {
	return filepath.Join(root, "backups", "db")
}

// prepareUpgrade runs before the database is opened for writing. When
// migrations are about to change existing data it backs that data up first.
func prepareUpgrade(root string) (*upgrade, error) {
	from, hasData, err := schemaState(filepath.Join(root, "jaz.sqlite"))
	if err != nil {
		return nil, fmt.Errorf("read the data version: %w", err)
	}
	to, err := newestMigration()
	if err != nil {
		return nil, err
	}
	if from > to {
		return nil, fmt.Errorf("This data was saved by a newer version of Design Insaeit Agent (data version %d, this app supports %d). Install the newer app, or restore a backup with: %s", from, to, restoreCommand("<id>"))
	}
	if !hasData || from == to {
		return nil, nil
	}
	const refused = "your data was not updated because it could not be backed up first: %w"
	stop, err := markMigrating(root)
	if err != nil {
		return nil, fmt.Errorf(refused, err)
	}
	up := &upgrade{root: root, from: from, to: to, id: time.Now().UTC().Format(backupIDLayout), stop: stop}
	if err := writeBackup(root, up.id, from, to); err != nil {
		stop()
		return nil, fmt.Errorf(refused, err)
	}
	return up, nil
}

// markMigrating keeps a fresh timestamp in .migrating, so the desktop shell
// can tell a long upgrade from a stuck server.
func markMigrating(root string) (func(), error) {
	if err := os.MkdirAll(backupsDir(root), 0o700); err != nil {
		return nil, err
	}
	marker := filepath.Join(backupsDir(root), ".migrating")
	beat := func() error {
		return writeAtomic(marker, []byte(time.Now().UTC().Format(time.RFC3339Nano)))
	}
	if err := beat(); err != nil {
		return nil, err
	}
	ticker := time.NewTicker(heartbeatInterval)
	quit, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		defer ticker.Stop()
		for {
			select {
			case <-quit:
				return
			case <-ticker.C:
				_ = beat()
			}
		}
	}()
	return func() {
		close(quit)
		<-stopped
		_ = os.Remove(marker)
	}, nil
}

func (u *upgrade) done() {
	if u != nil {
		u.stop()
	}
}

// failed keeps every backup of an earlier version: a later step can fail after
// earlier ones applied, and retries must not push out the original data.
func (u *upgrade) failed(err error) error {
	if u == nil {
		return err
	}
	pruneBackups(u.root, func(m backupManifest) bool { return m.FromVersion == u.from })
	return fmt.Errorf("%w\nYour data from before this update is saved. Restore it with: %s", err, restoreCommand(original(u.root, u.id, u.from, u.to)))
}

// original is the newest backup of the earliest version the update to version to
// started from.
func original(root, id string, from, to int64) string {
	backups, _ := ListBackups(root)
	for _, b := range backups {
		if b.ToVersion == to && b.FromVersion < from {
			id, from = b.ID, b.FromVersion
		}
	}
	return id
}

// restoreCommand names this program by path: the app does not put it on PATH.
func restoreCommand(id string) string {
	program, err := os.Executable()
	if err != nil {
		program = "jaz"
	}
	return fmt.Sprintf("%q backup restore %s", program, id)
}

func (u *upgrade) succeeded() {
	if u != nil {
		pruneBackups(u.root, func(backupManifest) bool { return true })
	}
}

func openReadOnly(path, extra string) (*sql.DB, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	dsn := url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(path), "/"), RawQuery: "mode=ro&_pragma=busy_timeout(5000)" + extra}
	return sql.Open("sqlite", dsn.String())
}

// schemaState reads the applied schema version without writing anything.
func schemaState(path string) (version int64, hasData bool, err error) {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return 0, false, nil
	}
	db, err := openReadOnly(path, "")
	if err != nil {
		return 0, false, err
	}
	defer db.Close()
	var tables, goose int
	if err := db.QueryRow(`SELECT count(*) FILTER (WHERE name <> 'goose_db_version' AND name NOT LIKE 'sqlite_%'),
		count(*) FILTER (WHERE name = 'goose_db_version') FROM sqlite_master WHERE type = 'table'`).Scan(&tables, &goose); err != nil {
		return 0, false, err
	}
	if goose > 0 {
		err = db.QueryRow(`SELECT coalesce(max(version_id), 0) FROM goose_db_version WHERE is_applied`).Scan(&version)
	}
	return version, tables > 0, err
}

func newestMigration() (newest int64, err error) {
	names, err := fs.Glob(migrationFS, "*.sql")
	if err != nil {
		return 0, err
	}
	for _, name := range names {
		version, err := goose.NumericComponent(name)
		if err != nil {
			return 0, err
		}
		newest = max(newest, version)
	}
	return newest, nil
}

// writeBackup builds the backup in a temporary folder and renames it into place,
// so a folder named like a backup is always complete.
func writeBackup(root, id string, from, to int64) error {
	root, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	dir := backupsDir(root)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// The caller holds the data lock, so these are from a crash.
	leftovers, _ := filepath.Glob(filepath.Join(dir, ".partial-*"))
	for _, leftover := range leftovers {
		if err := os.RemoveAll(leftover); err != nil {
			return err
		}
	}
	var names []string
	var total int64
	for _, name := range backupFiles {
		info, err := os.Stat(filepath.Join(root, name))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		names = append(names, name)
		total += info.Size()
		if wal, err := os.Stat(filepath.Join(root, name+"-wal")); err == nil {
			total += wal.Size()
		}
	}
	free, err := freeSpace(dir)
	if err != nil {
		return fmt.Errorf("check free disk space: %w", err)
	}
	if need := uint64(total) * 2; free < need {
		return fmt.Errorf("not enough disk space: the backup needs %d bytes free and only %d bytes are free; free some space and start again", need, free)
	}
	partial, err := os.MkdirTemp(dir, ".partial-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(partial)
	now := time.Now().UTC().Format(time.RFC3339)
	manifest := backupManifest{FromVersion: from, ToVersion: to, CreatedAt: now}
	for _, name := range names {
		target := filepath.Join(partial, name)
		if err := copyForBackup(filepath.Join(root, name), target); err != nil {
			return fmt.Errorf("back up %s: %w", name, err)
		}
		size, sum, err := hashFile(target)
		if err != nil {
			return err
		}
		manifest.Files = append(manifest.Files, backupFile{Name: name, Size: size, SHA256: sum})
	}
	if err := writeJSON(filepath.Join(partial, "manifest.json"), manifest); err != nil {
		return err
	}
	if err := os.Rename(partial, filepath.Join(dir, id)); err != nil {
		return err
	}
	// The desktop shell restores this one when the update fails, so a retry must
	// not point it at partly updated data.
	latest := filepath.Join(dir, original(root, id, from, to))
	if manifest, err = readManifest(latest); err != nil {
		return err
	}
	return writeJSON(filepath.Join(dir, "latest.json"), struct {
		Dir         string `json:"dir"`
		FromVersion int64  `json:"from_version"`
		ToVersion   int64  `json:"to_version"`
		CreatedAt   string `json:"created_at"`
	}{latest, manifest.FromVersion, to, manifest.CreatedAt})
}

func copyForBackup(source, target string) error {
	if filepath.Base(source) == keyFile {
		return copyFile(source, target)
	}
	db, err := openReadOnly(source, "")
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.Exec(`VACUUM INTO ?`, target); err != nil {
		return err
	}
	if err := os.Chmod(target, 0o600); err != nil {
		return err
	}
	return quickCheck(target)
}

func quickCheck(path string) error {
	db, err := openReadOnly(path, "&immutable=1")
	if err != nil {
		return err
	}
	defer db.Close()
	var result string
	if err := db.QueryRow(`PRAGMA quick_check`).Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return fmt.Errorf("%s is damaged: %s", filepath.Base(path), result)
	}
	return nil
}

// copyFile writes a new private, synced copy of source.
func copyFile(source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	return err
}

func hashFile(path string) (int64, string, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer file.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, file)
	return size, hex.EncodeToString(hash.Sum(nil)), err
}

func writeJSON(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return writeAtomic(path, data)
}

func writeAtomic(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func readManifest(dir string) (manifest backupManifest, err error) {
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return manifest, err
	}
	return manifest, json.Unmarshal(data, &manifest)
}

// backupIDs returns the finished backups under root, newest first. Anything
// else in the folder was not made here and is left alone.
func backupIDs(root string) ([]string, error) {
	entries, err := os.ReadDir(backupsDir(root))
	if os.IsNotExist(err) {
		return nil, nil
	}
	var ids []string
	for _, entry := range slices.Backward(entries) {
		if entry.IsDir() && backupID.MatchString(entry.Name()) {
			ids = append(ids, entry.Name())
		}
	}
	return ids, err
}

// pruneBackups removes all but the newest backups among those that match.
// Failing to prune never blocks the start.
func pruneBackups(root string, match func(backupManifest) bool) {
	ids, _ := backupIDs(root)
	kept := 0
	for _, id := range ids {
		dir := filepath.Join(backupsDir(root), id)
		manifest, err := readManifest(dir)
		if err != nil || !match(manifest) {
			continue
		}
		if kept++; kept > keepBackups {
			_ = os.RemoveAll(dir)
		}
	}
}

type Backup struct {
	ID string
	backupManifest
}

// ListBackups returns the backups that can be restored, newest first.
func ListBackups(root string) ([]Backup, error) {
	if root == "" {
		root = DefaultRoot()
	}
	ids, err := backupIDs(root)
	if err != nil {
		return nil, err
	}
	var backups []Backup
	for _, id := range ids {
		if manifest, err := readManifest(filepath.Join(backupsDir(root), id)); err == nil {
			backups = append(backups, Backup{ID: id, backupManifest: manifest})
		}
	}
	return backups, nil
}

// pendingRestore holds a restore that has been checked and committed to but may
// not be fully moved into place yet.
func pendingRestore(root string) string {
	return filepath.Join(root, ".restore-pending")
}

// RestoreBackup replaces the databases with those of a backup and returns the
// folder holding the replaced files. It refuses while the app runs.
func RestoreBackup(root, id string) (string, error) {
	if root == "" {
		root = DefaultRoot()
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	if !backupID.MatchString(id) {
		return "", fmt.Errorf("%q is not a backup id; see: jaz backup list", id)
	}
	dir := filepath.Join(backupsDir(root), id)
	manifest, err := readManifest(dir)
	if err != nil {
		return "", fmt.Errorf("read backup %s: %w", id, err)
	}
	release, err := lockRoot(root)
	if err != nil {
		return "", err
	}
	defer release()
	if err := finishRestore(root); err != nil {
		return "", err
	}
	staging := filepath.Join(root, ".restore-staging")
	if err := os.RemoveAll(staging); err != nil {
		return "", err
	}
	if err := os.Mkdir(staging, 0o700); err != nil {
		return "", err
	}
	defer os.RemoveAll(staging)
	if err := stageBackup(dir, staging, manifest); err != nil {
		return "", fmt.Errorf("backup %s cannot be restored: %w", id, err)
	}
	saved := filepath.Join(backupsDir(root), "before-restore-"+time.Now().UTC().Format(backupIDLayout))
	if err := saveCurrent(root, saved); err != nil {
		return "", fmt.Errorf("nothing was changed, the current data could not be saved: %w", err)
	}
	if err := os.Rename(staging, pendingRestore(root)); err != nil {
		return "", err
	}
	return saved, finishRestore(root)
}

// stageBackup copies the backup beside the live files and checks the copies.
func stageBackup(dir, staging string, manifest backupManifest) error {
	if !slices.ContainsFunc(manifest.Files, func(f backupFile) bool { return f.Name == "jaz.sqlite" }) {
		return fmt.Errorf("jaz.sqlite is missing")
	}
	for _, file := range manifest.Files {
		if !slices.Contains(backupFiles, file.Name) {
			return fmt.Errorf("unexpected file %q", file.Name)
		}
		target := filepath.Join(staging, file.Name)
		if err := copyFile(filepath.Join(dir, file.Name), target); err != nil {
			return err
		}
		_, sum, err := hashFile(target)
		if err != nil {
			return err
		}
		if sum != file.SHA256 {
			return fmt.Errorf("%s does not match its checksum", file.Name)
		}
		if file.Name != keyFile {
			if err := quickCheck(target); err != nil {
				return err
			}
		}
	}
	return nil
}

// saveCurrent copies the files byte for byte, so it works on damaged data too.
func saveCurrent(root, saved string) error {
	if err := os.Mkdir(saved, 0o700); err != nil {
		return err
	}
	for _, name := range backupFiles {
		for _, part := range []string{name, name + "-wal"} {
			err := copyFile(filepath.Join(root, part), filepath.Join(saved, part))
			if err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	return nil
}

// finishRestore moves a committed restore into place. It is safe to repeat.
func finishRestore(root string) error {
	pending := pendingRestore(root)
	for _, name := range backupFiles {
		source := filepath.Join(pending, name)
		if _, err := os.Stat(source); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return err
		}
		// A WAL left by the replaced database would be replayed into the new one.
		for _, stale := range []string{name + "-wal", name + "-shm"} {
			if err := os.Remove(filepath.Join(root, stale)); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		if err := renameFile(source, filepath.Join(root, name)); err != nil {
			return fmt.Errorf("finish restoring %s: %w", name, err)
		}
	}
	return os.RemoveAll(pending)
}
