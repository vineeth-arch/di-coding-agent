//go:build !windows

package qa

import (
	"os/exec"
	"syscall"
	"time"
)

// setProcessGroup makes the child a group leader. On cancel the whole group
// gets SIGTERM, then SIGKILL after grace, so grandchildren (the go test
// binary, node workers, webServers) cannot keep pipes open or linger.
func setProcessGroup(cmd *exec.Cmd, grace time.Duration) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		pid := cmd.Process.Pid
		err := syscall.Kill(-pid, syscall.SIGTERM)
		time.AfterFunc(grace, func() { syscall.Kill(-pid, syscall.SIGKILL) })
		return err
	}
	cmd.WaitDelay = grace + 2*time.Second
}

// killGroup is a best-effort SIGKILL of the child's process group.
func killGroup(cmd *exec.Cmd) {
	if cmd.Process != nil {
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
