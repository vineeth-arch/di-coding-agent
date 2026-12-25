//go:build windows

package qa

import (
	"os/exec"
	"time"
)

func setProcessGroup(cmd *exec.Cmd, grace time.Duration) { cmd.WaitDelay = grace }

func killGroup(cmd *exec.Cmd) {}
