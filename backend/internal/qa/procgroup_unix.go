//go:build !windows

package qa

import (
	"os/exec"
	"syscall"
)

// setProcessGroup makes the child a group leader and kills the whole group on
// cancel, so grandchildren (the go test binary, node workers) cannot keep the
// output pipes open and hang Run.
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
