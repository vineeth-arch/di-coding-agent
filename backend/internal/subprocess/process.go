package subprocess

import (
	"os/exec"
	"time"
)

const (
	// Give native agents time to persist rotated OAuth credentials before forcing exit.
	terminateGrace = 5 * time.Second
	// How long Wait keeps reading output after the process has exited. Only a
	// child that outlived the group kill can still hold those pipes open.
	stdioDrain = time.Second
)

func New(cmd *exec.Cmd) *Supervisor {
	prepareCommand(cmd)
	process := &Supervisor{cmd: cmd}
	if cmd.Cancel != nil {
		cmd.Cancel = process.Terminate
	}
	cmd.WaitDelay = stdioDrain
	return process
}

func (p *Supervisor) Terminate() error {
	return p.TerminateWithin(terminateGrace)
}
