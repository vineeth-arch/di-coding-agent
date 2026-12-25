//go:build !windows

package github

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestCancelKillsWholeProcessGroup(t *testing.T) {
	cfg := hermetic(t, "#!/bin/sh\nsleep 30 &\necho $! > \"$GH_CONFIG_DIR/pid\"\nwait\n", "sleep")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if b, err := os.ReadFile(filepath.Join(cfg, "pid")); err == nil && strings.HasSuffix(string(b), "\n") {
				break
			}
		}
		cancel()
	}()
	if _, err := NewService().ListIssues(ctx, "o/r", IssueFilter{}); !errors.Is(err, context.Canceled) {
		t.Fatal("expected cancellation, got", err)
	}
	b, err := os.ReadFile(filepath.Join(cfg, "pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	for deadline := time.Now().Add(6 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if syscall.Kill(pid, 0) != nil {
			return
		}
	}
	syscall.Kill(pid, syscall.SIGKILL)
	t.Fatalf("grandchild %d survived cancellation", pid)
}
