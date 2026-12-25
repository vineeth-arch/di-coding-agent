//go:build windows

package qa

import "os/exec"

func setProcessGroup(cmd *exec.Cmd) {}
