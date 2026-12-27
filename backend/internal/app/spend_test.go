package app

import (
	"context"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/providershub"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

func TestServerWiringStopsAPaidAgentLaunch(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("JAZ_ACP_CLAUDE_API_KEY", "test-key")
	root := t.TempDir()
	store, err := sqlitestore.New(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	manager := acp.NewManager(store, acp.Config{Root: root, Agents: map[string]acp.AgentConfig{
		acp.AgentClaude: {Command: "/does/not/exist"},
	}}, nil)
	di := &DIModuleServices{ProvidersHub: providershub.NewService(root, manager, nil, nil, store)}
	ConfigurePrivacy(manager, nil, nil, di)

	_, err = manager.Spawn(context.Background(), acp.SpawnRequest{ACPAgent: acp.AgentClaude, Slug: "paid"})
	if err == nil || !strings.Contains(err.Error(), "paid API is off") {
		t.Fatalf("spawn with an API key while the switch is off: %v", err)
	}
}
