//go:build unix

package registry

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestFIFOAndSymlinksNeverOpened(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, "package.json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, ".git", "config"), 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan ProjectProfile, 1)
	go func() { done <- Profile(dir) }()
	select {
	case p := <-done:
		if len(p.Evidence) != 0 {
			t.Fatalf("evidence from fifo: %+v", p.Evidence)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Profile hung on a FIFO")
	}

	// Symlinks (including .git/config) must not be followed.
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "package.json"), `{"dependencies":{"stripe":"1"}}`)
	writeFile(t, filepath.Join(outside, "config"), "[remote \"origin\"]\n\turl = git@github.com:a/b.git\n")
	d2 := t.TempDir()
	if err := os.Symlink(filepath.Join(outside, "package.json"), filepath.Join(d2, "package.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(d2, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "config"), filepath.Join(d2, ".git", "config")); err != nil {
		t.Fatal(err)
	}
	if p := Profile(d2); len(p.Evidence) != 0 || p.VCSHost != "" {
		t.Fatalf("symlink followed: %+v", p)
	}
}
