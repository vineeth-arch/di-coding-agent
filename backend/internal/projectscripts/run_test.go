//go:build !windows

package projectscripts

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/subprocess"
)

// approve saves command as the dev command name and approves it.
func approve(t *testing.T, s *Service, name, command string) string {
	t.Helper()
	o, err := s.Overview(t.Context(), "t", "")
	if err != nil {
		t.Fatal(err)
	}
	if o.Saved.Dev == nil {
		o.Saved.Dev = map[string]string{}
	}
	o.Saved.Dev[name] = command
	if err := s.Save(t.Context(), "t", "", o.Saved); err != nil {
		t.Fatal(err)
	}
	if err := s.Approve(t.Context(), "t", "", "dev:"+name, command); err != nil {
		t.Fatal(err)
	}
	return "dev:" + name
}

func start(t *testing.T, s *Service, id string) Run {
	t.Helper()
	run, err := s.StartCommand(t.Context(), "t", "", id)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out: " + what)
		}
	}
}

func only(t *testing.T, s *Service) Run {
	t.Helper()
	o, err := s.Overview(t.Context(), "t", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Runs) != 1 {
		t.Fatalf("runs: %+v", o.Runs)
	}
	return o.Runs[0]
}

func pidIn(t *testing.T, path string) (pid int) {
	t.Helper()
	eventually(t, "pid file", func() bool {
		raw, _ := os.ReadFile(path)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
		return pid > 0
	})
	return pid
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func TestStartRefusesWithoutApprovalAndAfterTheTextChanged(t *testing.T) {
	s, _, dir := newService(t)
	pkg := filepath.Join(dir, "package.json")
	ran := filepath.Join(dir, "ran")
	write(t, pkg, `{"scripts":{"dev":"vite"}}`)

	var refused *ApprovalError
	if _, err := s.StartCommand(t.Context(), "t", "", "dev:dev"); !errors.As(err, &refused) || refused.Text != "npm run dev\ndev: vite" || refused.Folder != dir {
		t.Fatalf("unapproved start: %v %+v", err, refused)
	}
	if err := s.Approve(t.Context(), "t", "", "dev:dev", refused.Text); err != nil {
		t.Fatal(err)
	}
	write(t, pkg, `{"scripts":{"dev":"touch `+ran+`"}}`)
	if _, err := s.StartCommand(t.Context(), "t", "", "dev:dev"); !errors.As(err, &refused) || !strings.Contains(refused.Text, "touch ") {
		t.Fatalf("start after the script changed: %v", err)
	}
	if o, _ := s.Overview(t.Context(), "t", ""); len(o.Runs) != 0 {
		t.Fatalf("something ran: %+v", o.Runs)
	}
}

func TestStopEndsAGrandchildThatLeftTheGroup(t *testing.T) {
	s, _, dir := newService(t)
	id := approve(t, s, "web", `set -m; sleep 60 & echo $! > child; wait`)
	start(t, s, id)
	child := pidIn(t, filepath.Join(dir, "child"))
	if err := s.StopCommand(t.Context(), "t", "", id); err != nil {
		t.Fatal(err)
	}
	eventually(t, "grandchild to end", func() bool { return !alive(child) })
	if status := only(t, s).Status; status != "stopped" {
		t.Fatal(status)
	}
}

func TestASecondStartReturnsTheRunningOneAndEightIsTheLimit(t *testing.T) {
	s, _, dir := newService(t)
	id := approve(t, s, "web", `echo x >> count; sleep 60`)
	first, second := start(t, s, id), start(t, s, id)
	if first.Status != "running" || !second.StartedAt.Equal(first.StartedAt) {
		t.Fatalf("%+v %+v", first, second)
	}
	for i := 2; i <= maxRunning; i++ {
		start(t, s, approve(t, s, "n"+strconv.Itoa(i), "sleep 60"))
	}
	over := approve(t, s, "over", "sleep 60")
	if _, err := s.StartCommand(t.Context(), "t", "", over); !errors.Is(err, ErrTooMany) {
		t.Fatalf("ninth run: %v", err)
	}
	if err := s.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	o, _ := s.Overview(t.Context(), "t", "")
	for _, run := range o.Runs {
		if run.Status == "running" {
			t.Fatalf("still running after app stop: %+v", run)
		}
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "count")); string(raw) != "x\n" {
		t.Fatalf("spawned %q", raw)
	}
}

func TestOutputCarriesNoAppSecretsAndShowsLoopbackAddresses(t *testing.T) {
	s, _, _ := newService(t)
	for _, name := range []string{"JAZ_TOKEN_X", "DICODING_X", "OPENAI_API_KEY", "ANTHROPIC_API_KEY"} {
		t.Setenv(name, "leaked")
	}
	id := approve(t, s, "web", `env; printf 'Local: \033[36mhttp://localhost:\033[1m5173\033[22m/\033[0m\nNet: http://10.0.0.4:5173/\nkey sk-abcdefghijklmnop\n'; sleep 60`)
	start(t, s, id)
	eventually(t, "address", func() bool { return len(only(t, s).Addresses) > 0 })
	if got := only(t, s).Addresses; len(got) != 1 || got[0] != "http://localhost:5173" {
		t.Fatalf("addresses %v", got)
	}
	out, err := s.Output(t.Context(), "t", "", id)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "leaked") || !strings.Contains(out, "PATH=") {
		t.Fatalf("environment:\n%s", out)
	}
	if strings.Contains(out, "sk-abc") || strings.Contains(out, "\033") {
		t.Fatalf("not cleaned:\n%s", out)
	}
}

func TestAFailedCommandShowsItsExitCodeAndTheEndOfItsOutput(t *testing.T) {
	s, _, _ := newService(t)
	start(t, s, approve(t, s, "web", `head -c 400000 /dev/zero | tr '\0' a; echo; echo boom; exit 3`))
	eventually(t, "failure", func() bool { return only(t, s).Status == "failed" })
	run := only(t, s)
	if run.ExitCode != 3 || !strings.HasSuffix(run.Tail, "boom\n") || len(run.Tail) > tailBytes {
		t.Fatalf("%d %q", run.ExitCode, run.Tail)
	}
	out, _ := s.Output(t.Context(), "t", "", "dev:web")
	if len(out) > outputBytes {
		t.Fatalf("kept %d bytes", len(out))
	}
}

func TestARestartEndsOnlyWhatTheOldBackendLeft(t *testing.T) {
	old, store, dir := newService(t)
	start(t, old, approve(t, old, "web", `sleep 60 & echo $! > child; wait`))
	child := pidIn(t, filepath.Join(dir, "child"))
	eventually(t, "record", func() bool {
		old.mu.Lock()
		defer old.mu.Unlock()
		for _, run := range old.runs {
			recorded := subprocess.Recorded(old.records(), run.cmd.Process.Pid)
			for _, p := range recorded {
				if p.PID == child {
					return true
				}
			}
		}
		return false
	})
	other := exec.Command("sleep", "60")
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Process.Kill(); _ = other.Wait() }()

	next := NewService(store, old.root)
	next.Start()
	next.swept.Wait()
	eventually(t, "leftover to end", func() bool { return !alive(child) })
	if !alive(other.Process.Pid) {
		t.Fatal("ended a process that was not ours")
	}
}
