//go:build windows

package acp

import "os/exec"

func isolateProcess(*exec.Cmd) {}
