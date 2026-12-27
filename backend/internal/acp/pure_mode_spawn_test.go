package acp_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/coordinator"
	"github.com/gluonfield/jaz/backend/internal/storage"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

// A thread created with PureMode must start its Claude session with no Jaz
// prompt append and no Jaz MCP servers; a normal thread keeps both.
func TestSpawnPureModeStartsStockClaudeSession(t *testing.T) {
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	root := t.TempDir()
	requestLog := filepath.Join(root, "requests.jsonl")
	manager := newFakeNamedAgentManagerWithOptions(t, store, root, acp.AgentClaude, map[string]string{
		"JAZ_FAKE_ACP_RESUME": "1", "JAZ_FAKE_ACP_REQUEST_LOG": requestLog,
	}, "", "", func(cfg *acp.Config) {
		builder := coordinator.NewBuilder(root, "", "", nil)
		cfg.SystemPrompt = builder
		cfg.TurnContext = builder.TurnContext
	})
	t.Cleanup(manager.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	pure, err := manager.Spawn(ctx, acp.SpawnRequest{ACPAgent: acp.AgentClaude, Slug: "pure", PureMode: true})
	if err != nil {
		t.Fatal(err)
	}
	sendAndWait(t, ctx, manager, pure.SessionID, "hi")
	if on, err := store.ThreadPureMode(pure.SessionID); err != nil || !on {
		t.Fatalf("pure_mode not stored: %v %v", on, err)
	}
	normal, err := manager.Spawn(ctx, acp.SpawnRequest{ACPAgent: acp.AgentClaude, Slug: "normal"})
	if err != nil {
		t.Fatal(err)
	}
	sendAndWait(t, ctx, manager, normal.SessionID, "hi")

	var news []map[string]json.RawMessage
	for _, request := range readFakeACPRequests(t, requestLog) {
		if request.Method != "session/new" {
			continue
		}
		var params map[string]json.RawMessage
		if err := json.Unmarshal(request.Params, &params); err != nil {
			t.Fatal(err)
		}
		news = append(news, params)
	}
	if len(news) != 2 {
		t.Fatalf("session/new count = %d, want 2", len(news))
	}
	var pureMeta, normalMeta map[string]json.RawMessage
	_ = json.Unmarshal(news[0]["_meta"], &pureMeta)
	_ = json.Unmarshal(news[1]["_meta"], &normalMeta)
	if _, ok := pureMeta["systemPrompt"]; ok {
		t.Fatalf("pure session/new kept Jaz prompt: %s", news[0]["_meta"])
	}
	if string(news[0]["mcpServers"]) != "[]" {
		t.Fatalf("pure session/new kept MCP servers: %s", news[0]["mcpServers"])
	}
	if _, ok := normalMeta["systemPrompt"]; !ok {
		t.Fatalf("normal session/new lost Jaz prompt: %s", news[1]["_meta"])
	}
}

// The canonical POST /v1/threads path creates threads through CreateThread,
// not Spawn; it must store pure_mode too.
func TestCreateThreadStoresPureMode(t *testing.T) {
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	root := t.TempDir()
	manager := newFakeNamedAgentManagerWithOptions(t, store, root, acp.AgentClaude, nil, "", "")
	t.Cleanup(manager.Close)
	for _, pure := range []bool{true, false} {
		result, err := manager.CreateThread(t.Context(), acp.SpawnRequest{ACPAgent: acp.AgentClaude, PureMode: pure}, storage.ThreadCreation{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := store.ThreadPureMode(result.Session.ID); err != nil || got != pure {
			t.Fatalf("pure=%v: stored %v, err %v", pure, got, err)
		}
	}
}
