//go:build !windows

package acp

import (
	"os/exec"
	"syscall"
)

// isolateProcess puts the command in its own process group and, on cancel,
// kills the whole group so helpers git spawns can't outlive the timeout.
func isolateProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
