//go:build !windows

package github

import (
	"os/exec"
	"syscall"
	"time"
)

// configureGroup puts the child in its own process group and, on cancel, terminates the whole
// group (SIGTERM, then SIGKILL after the grace period) so grandchildren cannot outlive the request.
func configureGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		pid := cmd.Process.Pid
		_ = syscall.Kill(-pid, syscall.SIGTERM)
		time.AfterFunc(killGrace, func() { _ = syscall.Kill(-pid, syscall.SIGKILL) })
		return nil
	}
}
