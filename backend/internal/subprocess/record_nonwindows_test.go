//go:build !windows

package subprocess

import (
	"os/exec"
	"syscall"
	"testing"
	"time"
)

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// The backend dies without stopping its agent, which then exits by itself and
// leaves children both inside and outside its process group.
func TestSweepEndsWhatAKilledBackendLeft(t *testing.T) {
	for name, script := range map[string]string{
		"in the group":      `/bin/sleep 60 & read line`,
		"outside the group": `set -m; /bin/sleep 60 & read line`,
	} {
		t.Run(name, func(t *testing.T) {
			cmd := exec.Command("/bin/sh", "-c", script)
			New(cmd)
			stdin, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			var child Process
			eventually(t, "the child", func() bool {
				for _, p := range Tree(cmd.Process.Pid) {
					if p.Exe == "sleep" {
						child = p
					}
				}
				return child.PID != 0
			})
			t.Cleanup(func() { _ = syscall.Kill(child.PID, syscall.SIGKILL) })
			dir := t.TempDir()
			never := make(chan struct{})
			Watch(dir, cmd.Process.Pid, never)
			eventually(t, "the child to be recorded", func() bool {
				return len(Recorded(dir, cmd.Process.Pid)) > 1
			})
			_ = stdin.Close()
			_ = cmd.Wait()
			if len(running([]Process{child})) != 1 {
				t.Fatal("the child did not outlive its parent")
			}
			Sweep(dir)
			eventually(t, "the child to end", func() bool { return len(running([]Process{child})) == 0 })
		})
	}
}

func TestEndLeavesAProcessThatOnlySharesThePID(t *testing.T) {
	cmd := exec.Command("/bin/sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	var found []Process
	eventually(t, "the process", func() bool { found = Tree(cmd.Process.Pid); return len(found) == 1 })
	earlier, other := found[0], found[0]
	earlier.Started = earlier.Started.Add(-time.Hour)
	other.Exe = "agent"
	if ended := End([]Process{earlier, other}, time.Second); ended != 0 {
		t.Fatalf("ended %d processes that were not the recorded ones", ended)
	}
	if syscall.Kill(cmd.Process.Pid, 0) != nil {
		t.Fatal("the process was signalled")
	}
}

// A launcher script replaces itself with the real agent after the first record.
func TestRecordFollowsAnAgentThatExecsAnotherProgram(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", "read line; exec /bin/sleep 60")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	dir, done := t.TempDir(), make(chan struct{})
	t.Cleanup(func() { close(done) })
	Watch(dir, cmd.Process.Pid, done)
	_ = stdin.Close()
	eventually(t, "the new executable to be recorded", func() bool {
		recorded := Recorded(dir, cmd.Process.Pid)
		return len(recorded) == 1 && recorded[0].Exe == "sleep"
	})
}
