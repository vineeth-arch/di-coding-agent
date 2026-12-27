//go:build windows

package acp

import "os/exec"

func killGroupOnCancel(*exec.Cmd) {}
