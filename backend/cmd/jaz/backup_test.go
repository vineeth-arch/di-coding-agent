package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

func TestBackupCommandListsAndRestores(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("DICODING_HOME", root)
	store, err := sqlitestore.New(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	const id = "20260101T000000.000000Z"
	dir := filepath.Join(root, "backups", "db", id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "jaz.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	manifest := fmt.Sprintf(`{"from_version":129,"to_version":130,"created_at":"2026-01-01T00:00:00Z","files":[{"name":"jaz.sqlite","size":%d,"sha256":"%x"}]}`, len(data), sha256.Sum256(data))
	for name, content := range map[string][]byte{"jaz.sqlite": data, "manifest.json": []byte(manifest)} {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args ...string) string {
		t.Helper()
		args, action := commandArgs(append([]string{"backup"}, args...))
		if action != mainBackup {
			t.Fatalf("action = %v", action)
		}
		var out bytes.Buffer
		if err := runBackup(args, &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	if out := run("list"); !strings.Contains(out, id) || !strings.Contains(out, "129") {
		t.Fatalf("list = %q", out)
	}
	if out := run("restore", id); !strings.Contains(out, "before-restore-") {
		t.Fatalf("restore = %q", out)
	}
	for _, args := range [][]string{nil, {"restore"}, {"restore", "../x"}, {"delete", id}} {
		if err := runBackup(args, &bytes.Buffer{}); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}
