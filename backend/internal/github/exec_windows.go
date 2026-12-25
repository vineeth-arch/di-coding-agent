//go:build windows

package github

import "os/exec"

func configureGroup(cmd *exec.Cmd) {
	cmd.Cancel = func() error { return cmd.Process.Kill() }
}
