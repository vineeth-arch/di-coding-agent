package subprocess

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"
)

const (
	recordEvery = 2 * time.Second
	sweepGrace  = 2 * time.Second
)

// Watch records the agent at pid, and what runs below it, in dir until done
// closes. A backend that is killed leaves the record for the next Sweep.
func Watch(dir string, pid int, done <-chan struct{}) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	record(dir, pid)
	go func() {
		// ponytail: one ps call per agent every 2s; share one if agents are many.
		ticker := time.NewTicker(recordEvery)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				_ = os.Remove(recordPath(dir, pid))
				return
			case <-ticker.C:
				record(dir, pid)
			}
		}
	}()
}

func recordPath(dir string, pid int) string {
	return filepath.Join(dir, strconv.Itoa(pid)+".json")
}

// Recorded is what Watch has seen of the agent at pid, the agent first.
func Recorded(dir string, pid int) []Process {
	raw, err := os.ReadFile(recordPath(dir, pid))
	if err != nil {
		return nil
	}
	var out []Process
	if json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}

// record keeps what was seen and still runs, as a child whose parent has exited
// is no longer found below the agent.
func record(dir string, pid int) {
	seen := Recorded(dir, pid)
	tree := Tree(pid)
	if len(seen) == 0 {
		seen = tree
	} else {
		seen = append(seen[:1], running(seen[1:])...)
		for _, p := range tree {
			if !slices.ContainsFunc(seen, p.is) {
				seen = append(seen, p)
			}
		}
	}
	if raw, err := json.Marshal(seen); err == nil && len(seen) > 0 {
		_ = os.WriteFile(recordPath(dir, pid), raw, 0o600)
	}
}

// Sweep ends what the records in dir say a killed backend left running, and
// reports how many processes that was. Only call it while no other backend uses
// dir.
func Sweep(dir string) (ended int) {
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	for _, file := range files {
		pid, err := strconv.Atoi(filepath.Base(file[:len(file)-len(".json")]))
		if err != nil {
			continue
		}
		if recorded := Recorded(dir, pid); len(recorded) > 0 {
			ended += End(leftovers(recorded), sweepGrace)
		}
		_ = os.Remove(file)
	}
	return ended
}

func leftovers(recorded []Process) []Process {
	agent, all := recorded[0], processes()
	targets := slices.Clone(recorded)
	for _, p := range running(recorded) {
		targets = append(targets, Tree(p.PID)...)
	}
	// Its group outlives the agent, and the system gives the group's number to
	// no new process while a member lives. A process that now has the agent's
	// PID is someone else's group.
	reused := slices.ContainsFunc(all, func(p Process) bool { return p.PID == agent.PID && !p.is(agent) })
	for _, p := range all {
		if !reused && p.PGID == agent.PID && !p.Started.Before(agent.Started) && (p.PID == agent.PID || p.PPID == 1 || slices.ContainsFunc(targets, p.is)) {
			targets = append(targets, p)
		}
	}
	return targets
}
