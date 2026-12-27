package acp_test

import (
	"context"
	"os"
	"path/filepath"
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
