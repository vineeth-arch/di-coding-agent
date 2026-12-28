package acp

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func writeSettings(t *testing.T, dir, name, command string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, name), `{"statusLine":{"type":"command","command":`+quoteJSON(command)+`}}`)
}

func quoteJSON(s string) string { return `"` + s + `"` }

func TestStatusLineIgnoresProjectSettings(t *testing.T) {
	user, project := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", user)
	writeSettings(t, filepath.Join(project, ".claude"), "settings.json", "echo project")
	writeSettings(t, filepath.Join(project, ".claude"), "settings.local.json", "echo local")
	if got := StatusLineCommand(); got != "" {
		t.Fatalf("project settings ran: %q", got)
	}
	writeSettings(t, user, "settings.json", "echo user")
	if got := StatusLineCommand(); got != "echo user" {
		t.Fatalf("user = %q", got)
	}
}

func TestStatusLineCapsOutput(t *testing.T) {
	user, project := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", user)
	writeSettings(t, user, "settings.json", "head -c 300000 /dev/zero | tr '\\\\0' x")
	got, _ := (&StatusLineRunner{}).Run(context.Background(), NewStatusLineInput("s", project, "", "m", "M"))
	if len(got) != statusLineMaxOutput {
		t.Fatalf("len = %d", len(got))
	}
}

func TestStatusLineRunnerFeedsJSONAndThrottles(t *testing.T) {
	user, project := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", user)
	// Echo the model name from stdin JSON plus a counter file to prove throttling.
	counter := filepath.Join(t.TempDir(), "n")
	writeSettings(t, user, "settings.json", `jq -r .model.display_name; echo x >> `+counter)
	if _, err := os.Stat("/usr/bin/jq"); err != nil {
		writeSettings(t, user, "settings.json", `cat > /dev/null; echo ran; echo x >> `+counter)
	}
	clock := time.Unix(1000, 0)
	runner := &StatusLineRunner{now: func() time.Time { return clock }}
	in := NewStatusLineInput("s1", project, "", "claude-opus", "Opus")
	first, _ := runner.Run(context.Background(), in)
	if first == "" {
		t.Fatal("empty status line")
	}
	clock = clock.Add(100 * time.Millisecond)
	got, wait := runner.Run(context.Background(), in)
	if got != first || wait != statusLineThrottle-100*time.Millisecond {
		t.Fatalf("throttled = %q, wait %v", got, wait)
	}
	clock = clock.Add(time.Second)
	runner.Run(context.Background(), in)
	if raw, _ := os.ReadFile(counter); string(raw) != "x\nx\n" {
		t.Fatalf("command ran %q", raw)
	}
}

func TestStatusLineRunnerTimesOut(t *testing.T) {
	user, project := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", user)
	pidFile := filepath.Join(t.TempDir(), "pid")
	writeSettings(t, user, "settings.json", "sleep 30 & echo $! > "+pidFile+"; wait")
	start := time.Now()
	if got, _ := (&StatusLineRunner{}).Run(context.Background(), NewStatusLineInput("s", project, "", "m", "M")); got != "" {
		t.Fatalf("out = %q", got)
	}
	if time.Since(start) > 4*time.Second {
		t.Fatal("did not time out")
	}
	raw, _ := os.ReadFile(pidFile)
	pid, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
	time.Sleep(200 * time.Millisecond)
	if pid == 0 || exec.Command("kill", "-0", strconv.Itoa(pid)).Run() == nil {
		t.Fatalf("child %d survived the timeout", pid)
	}
}

func TestStatusLineRunnerKeepsNewerResultWhenOlderRunFinishesLast(t *testing.T) {
	user, project := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", user)
	// The first run is slow and prints "old"; the second is fast and prints "new".
	flag := filepath.Join(t.TempDir(), "second")
	writeSettings(t, user, "settings.json", "if [ -e "+flag+" ]; then echo new; else sleep 1; echo old; fi")
	var clock atomic.Int64
	runner := &StatusLineRunner{now: func() time.Time { return time.Unix(clock.Load(), 0) }}
	in := NewStatusLineInput("s", project, "", "m", "M")
	done := make(chan string)
	go func() { out, _ := runner.Run(context.Background(), in); done <- out }()
	time.Sleep(200 * time.Millisecond)
	writeFile(t, flag, "")
	clock.Add(1)
	if out, _ := runner.Run(context.Background(), in); out != "new" {
		t.Fatalf("second = %q", out)
	}
	if out := <-done; out != "new" {
		t.Fatalf("stale run replaced the newer result with %q", out)
	}
}
