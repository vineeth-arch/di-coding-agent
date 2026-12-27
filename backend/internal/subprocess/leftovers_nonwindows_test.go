//go:build !windows

package subprocess

import (
	"io"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

// A child outside the group survives the group kill with the output pipe open.
func TestWaitDoesNotLingerOnAPipeHeldOutsideTheGroup(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", `set -m; /bin/sleep 60 & exit 0`)
	New(cmd)
	cmd.Stderr = io.MultiWriter(io.Discard)
	cmd.Stdout = io.MultiWriter(io.Discard)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
	started := time.Now()
	_ = cmd.Wait()
	if took := time.Since(started); took > 4*time.Second {
		t.Fatalf("Wait took %s after the process had exited", took)
	}
}
