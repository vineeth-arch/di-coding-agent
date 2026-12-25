//go:build !windows

package qa

import (
	"context"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

// A child that ignores SIGTERM must still die after the grace period, along
// with its own children.
func TestProcessGroupEscalatesToKill(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, "sh", "-c", `trap "" TERM; sleep 60 & wait`)
	setProcessGroup(cmd, 1*time.Second)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pgid := cmd.Process.Pid
	time.AfterFunc(300*time.Millisecond, cancel)
	start := time.Now()
	cmd.Wait()
	if time.Since(start) > 10*time.Second {
		t.Fatalf("took %s", time.Since(start))
	}
	time.Sleep(200 * time.Millisecond)
	if err := syscall.Kill(-pgid, 0); err == nil {
		t.Fatal("process group still alive")
	}
}

func TestKillGroupAfterExit(t *testing.T) {
	cmd := exec.CommandContext(context.Background(), "sh", "-c", "sleep 60 & echo started")
	setProcessGroup(cmd, time.Second)
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	pgid := cmd.Process.Pid
	killGroup(cmd)
	time.Sleep(200 * time.Millisecond)
	if err := syscall.Kill(-pgid, 0); err == nil {
		t.Fatal("lingering child survived killGroup")
	}
}
