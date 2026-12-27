package subprocess

import (
	"os"
	"slices"
	"time"
)

// Process identifies a running process by more than its PID, which the system
// reuses.
type Process struct {
	PID     int       `json:"pid"`
	PPID    int       `json:"-"`
	PGID    int       `json:"-"`
	Started time.Time `json:"started"`
	Exe     string    `json:"exe"`
}

func (p Process) is(q Process) bool {
	return p.PID == q.PID && p.Exe == q.Exe && p.Started.Equal(q.Started)
}

// Tree is root and everything below it, whatever group each one moved to.
func Tree(root int) []Process { return tree(processes(), root) }

func tree(all []Process, root int) []Process {
	var out []Process
	for _, p := range all {
		if p.PID == root {
			out = append(out, p)
		}
	}
	for i := 0; i < len(out); i++ {
		for _, p := range all {
			if p.PPID == out[i].PID {
				out = append(out, p)
			}
		}
	}
	return out
}

// running is those of recorded that are still the same processes.
func running(recorded []Process) []Process {
	// Asking about each PID is free; listing every process is not.
	if !slices.ContainsFunc(recorded, func(p Process) bool { return exists(p.PID) }) {
		return nil
	}
	var out []Process
	for _, p := range processes() {
		if p.PID > 1 && p.PID != os.Getpid() && slices.ContainsFunc(recorded, p.is) {
			out = append(out, p)
		}
	}
	return out
}

// End stops those of recorded that still run: SIGTERM, then SIGKILL after grace.
// It never signals a PID whose start time or executable has changed.
func End(recorded []Process, grace time.Duration) (ended int) {
	alive := running(recorded)
	ended = len(alive)
	for _, p := range alive {
		signal(p.PID, false)
	}
	for deadline := time.Now().Add(grace); len(alive) > 0 && time.Now().Before(deadline); alive = running(alive) {
		time.Sleep(20 * time.Millisecond)
	}
	for _, p := range alive {
		signal(p.PID, true)
	}
	return ended
}
