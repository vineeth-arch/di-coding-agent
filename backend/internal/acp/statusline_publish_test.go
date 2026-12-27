package acp_test

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

func latestStatusLine(t *testing.T, store *sqlitestore.Store, id string) string {
	t.Helper()
	events, err := store.LoadSessionEvents(id)
	if err != nil {
		t.Fatal(err)
	}
	line := ""
	for _, event := range events {
		if event.Type == sessionevents.TypeAgentSession && event.AgentSession != nil {
			line = event.AgentSession.StatusLine
		}
	}
	return line
}

func TestAgentSessionCarriesStatusLineFromUserCommand(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", configDir)
	if err := os.WriteFile(filepath.Join(configDir, "settings.json"),
		[]byte(`{"statusLine":{"type":"command","command":"cat >/dev/null; echo fake-status"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	manager := newFakeNamedAgentManagerWithOptions(t, store, t.TempDir(), acp.AgentClaude, nil, "", "")
	defer manager.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	spawned, err := manager.Spawn(ctx, acp.SpawnRequest{ACPAgent: acp.AgentClaude, Slug: "status-line"})
	if err != nil {
		t.Fatal(err)
	}
	sendAndWait(t, ctx, manager, spawned.Session.ID, "hello")
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if latestStatusLine(t, store, spawned.Session.ID) == "fake-status" {
			return
		}
	}
	t.Fatalf("status_line = %q", latestStatusLine(t, store, spawned.Session.ID))
}

func TestAgentSessionHasNoStatusLineWithoutCommand(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	manager := newFakeNamedAgentManagerWithOptions(t, store, t.TempDir(), acp.AgentClaude, nil, "", "")
	defer manager.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	spawned, err := manager.Spawn(ctx, acp.SpawnRequest{ACPAgent: acp.AgentClaude, Slug: "no-status-line"})
	if err != nil {
		t.Fatal(err)
	}
	sendAndWait(t, ctx, manager, spawned.Session.ID, "hello")
	if got := latestStatusLine(t, store, spawned.Session.ID); got != "" {
		t.Fatalf("status_line = %q", got)
	}
}

func statusLineFixture(t *testing.T, command string) (*acp.Manager, *sqlitestore.Store, string, context.Context) {
	t.Helper()
	configDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", configDir)
	settings := filepath.Join(configDir, "settings.json")
	if command != "" {
		if err := os.WriteFile(settings, []byte(`{"statusLine":{"type":"command","command":"`+command+`"}}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	manager := newFakeNamedAgentManagerWithOptions(t, store, t.TempDir(), acp.AgentClaude, nil, "", "")
	t.Cleanup(manager.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	t.Cleanup(cancel)
	spawned, err := manager.Spawn(ctx, acp.SpawnRequest{ACPAgent: acp.AgentClaude, Slug: "status-line-extra"})
	if err != nil {
		t.Fatal(err)
	}
	return manager, store, spawned.Session.ID, ctx
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(6 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestStatusLineTrailingRunReflectsFinalState(t *testing.T) {
	counter := filepath.Join(t.TempDir(), "runs")
	manager, store, id, ctx := statusLineFixture(t, "cat >/dev/null; echo x >> "+counter+"; wc -l < "+counter+" | tr -d ' '")
	sendAndWait(t, ctx, manager, id, "hello")
	runs := func() string {
		raw, _ := os.ReadFile(counter)
		return strconv.Itoa(strings.Count(string(raw), "x"))
	}
	// Triggers inside one throttle window collapse into one run plus one
	// trailing run; the published line must be that last run's, not the first.
	eventually(t, "trailing run", func() bool {
		return runs() != "1" && latestStatusLine(t, store, id) == runs()
	})
}

func TestStatusLineClearedWhenCommandIsRemoved(t *testing.T) {
	manager, store, id, ctx := statusLineFixture(t, "cat >/dev/null; echo shown")
	sendAndWait(t, ctx, manager, id, "one")
	eventually(t, "status line", func() bool { return latestStatusLine(t, store, id) == "shown" })
	if err := os.Remove(filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "settings.json")); err != nil {
		t.Fatal(err)
	}
	sendAndWait(t, ctx, manager, id, "two")
	eventually(t, "cleared status line", func() bool { return latestStatusLine(t, store, id) == "" })
}
