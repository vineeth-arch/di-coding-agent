package acp

import (
	"context"
	"os"
	"path/filepath"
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

func TestStatusLinePrefersLocalThenProjectThenUser(t *testing.T) {
	user, project := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", user)
	writeSettings(t, user, "settings.json", "echo user")
	if got := StatusLineCommand(project); got != "echo user" {
		t.Fatalf("user = %q", got)
	}
	writeSettings(t, filepath.Join(project, ".claude"), "settings.json", "echo project")
	if got := StatusLineCommand(project); got != "echo project" {
		t.Fatalf("project = %q", got)
	}
	writeSettings(t, filepath.Join(project, ".claude"), "settings.local.json", "echo local")
	if got := StatusLineCommand(project); got != "echo local" {
		t.Fatalf("local = %q", got)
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
	first := runner.Run(context.Background(), in)
	if first == "" {
		t.Fatal("empty status line")
	}
	clock = clock.Add(100 * time.Millisecond)
	if got := runner.Run(context.Background(), in); got != first {
		t.Fatalf("throttled = %q", got)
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
	writeSettings(t, user, "settings.json", "sleep 10")
	start := time.Now()
	if got := (&StatusLineRunner{}).Run(context.Background(), NewStatusLineInput("s", project, "", "m", "M")); got != "" {
		t.Fatalf("out = %q", got)
	}
	if time.Since(start) > 4*time.Second {
		t.Fatal("did not time out")
	}
}
