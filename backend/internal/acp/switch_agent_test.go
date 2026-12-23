package acp_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/charmbracelet/log"
	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/modelcatalog"
	"github.com/gluonfield/jaz/backend/internal/provider"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
	"github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

func newTwoAgentManager(t *testing.T, store acp.Store, workspace string) *acp.Manager {
	t.Helper()
	agent := func() acp.AgentConfig {
		return acp.AgentConfig{
			Command: os.Args[0],
			Args:    []string{"-test.run=TestFakeACPAgentProcess"},
			Env: map[string]string{
				"JAZ_FAKE_ACP_AGENT":                  "1",
				"JAZ_FAKE_ACP_LOAD":                   "1",
				"JAZ_FAKE_ACP_EXPECT_PROMPT_TRIGGER":  "hello",
				"JAZ_FAKE_ACP_EXPECT_PROMPT_CONTAINS": "prior turn",
				"JAZ_FAKE_ACP_MATERIALIZED_SESSION":   filepath.Join(t.TempDir(), "session"),
			},
		}
	}
	manager := acp.NewManager(store, acp.Config{
		Root:      t.TempDir(),
		Workspace: workspace,
		Agents:    map[string]acp.AgentConfig{acp.AgentCodex: agent(), acp.AgentClaude: agent()},
	}, log.New(io.Discard))
	t.Cleanup(manager.Close)
	return manager
}

func TestSwitchAgentStartsAFreshNativeSessionThatSurvivesARestart(t *testing.T) {
	store, err := sqlite.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	workspace := t.TempDir()
	manager := newTwoAgentManager(t, store, workspace)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	spawned, err := manager.Spawn(ctx, acp.SpawnRequest{ACPAgent: acp.AgentCodex, Slug: "switching-bot"})
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.AppendUserMessage(store, spawned.SessionID, "prior turn", nil, nil, false); err != nil {
		t.Fatal(err)
	}
	if err := store.AppendSessionEvents(spawned.SessionID, sessionevents.Event{Type: sessionevents.TypeACPMessage, Content: "prior reply"}); err != nil {
		t.Fatal(err)
	}

	if err := manager.SetThreadModel(ctx, spawned.SessionID, acp.SpawnRequest{ACPAgent: acp.AgentClaude}); err != nil {
		t.Fatal(err)
	}
	switched, err := store.LoadSession(spawned.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if switched.RuntimeRef.Agent != acp.AgentClaude || switched.RuntimeRef.SessionID != "" {
		t.Fatalf("switched session = agent %q, native session %q", switched.RuntimeRef.Agent, switched.RuntimeRef.SessionID)
	}

	manager.Close()
	restarted := newTwoAgentManager(t, store, workspace)
	job, err := restarted.Send(ctx, acp.SendRequest{Session: spawned.SessionID, Message: "hello", Completion: acp.CompletionInline})
	if err != nil {
		t.Fatalf("first turn after the switch: %v", err)
	}
	if job.ACPAgent != acp.AgentClaude {
		t.Fatalf("turn ran on %q", job.ACPAgent)
	}
	if done, err := restarted.Wait(ctx, acp.WaitRequest{Session: spawned.SessionID, Timeout: 10 * time.Second}); err != nil || done.State != acp.StateIdle {
		t.Fatalf("first turn after the switch = %#v, %v", done, err)
	}
	resumed, err := store.LoadSession(spawned.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if resumed.RuntimeRef.SessionID == "" {
		t.Fatal("the new agent's native session was not kept after its first prompt")
	}
}

func TestRunningModelSelectionValidatesBeforeReplacingPending(t *testing.T) {
	store, err := sqlite.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	manager := newTwoAgentManager(t, store, t.TempDir())
	ctx := t.Context()
	spawned, err := manager.Spawn(ctx, acp.SpawnRequest{ACPAgent: acp.AgentCodex, Slug: "pending-model"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StartSessionTurn(spawned.SessionID, storage.Turn{ID: "current"}); err != nil {
		t.Fatal(err)
	}
	if err := manager.SetThreadModel(ctx, spawned.SessionID, acp.SpawnRequest{ACPAgent: acp.AgentClaude, Model: "next-model"}); err != nil {
		t.Fatal(err)
	}
	if err := manager.SetThreadModel(ctx, spawned.SessionID, acp.SpawnRequest{ACPAgent: "missing-agent"}); err == nil {
		t.Fatal("unknown agent replaced a valid pending selection")
	}
	active, err := store.LoadSession(spawned.SessionID)
	if err != nil || active.RuntimeRef.Agent != acp.AgentCodex || active.Turn == nil || active.Turn.NextAgent == nil || active.Turn.NextAgent.Agent != acp.AgentClaude || active.Turn.NextAgent.Model != "next-model" || !active.Turn.NextAgent.PreserveContext {
		t.Fatalf("pending choice = %+v, %v", active, err)
	}
}

func TestIdleAndRunningSwitchToNonProviderAgentWithCatalog(t *testing.T) {
	store, err := sqlite.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	fakeEnv := map[string]string{
		"JAZ_FAKE_ACP_AGENT":      "1",
		"JAZ_FAKE_ACP_SET_CONFIG": "1",
	}
	manager := acp.NewManager(store, acp.Config{
		Root:         t.TempDir(),
		Workspace:    t.TempDir(),
		ModelCatalog: modelcatalog.NewService(nil),
		Agents: map[string]acp.AgentConfig{
			acp.AgentCodex: {
				Command:                 os.Args[0],
				Args:                    []string{"-test.run=TestFakeACPAgentProcess"},
				ProviderMode:            acp.AgentProviderModeAgentDefaults,
				ModelProviderCapability: provider.CapabilityResponses,
				ModelProvider:           provider.ProviderOpenAI,
				Model:                   provider.OpenAIModelGPT6Astra,
				ReasoningEffort:         "high",
				Env:                     fakeEnv,
			},
			acp.AgentClaude: {
				Command:         os.Args[0],
				Args:            []string{"-test.run=TestFakeACPAgentProcess"},
				Model:           "sonnet",
				ReasoningEffort: "high",
				Env:             fakeEnv,
			},
			acp.AgentGrok: {
				Command:         os.Args[0],
				Args:            []string{"-test.run=TestFakeACPAgentProcess"},
				Model:           "grok-4.7",
				ReasoningEffort: "high",
				Env:             fakeEnv,
			},
		},
	}, log.New(io.Discard))
	t.Cleanup(manager.Close)
	ctx := t.Context()

	spawned, err := manager.Spawn(ctx, acp.SpawnRequest{ACPAgent: acp.AgentCodex, Slug: "switch-to-claude"})
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.SetThreadModel(ctx, spawned.SessionID, acp.SpawnRequest{
		ACPAgent:        acp.AgentClaude,
		Model:           "opus[1m]",
		ReasoningEffort: "medium",
	}); err != nil {
		t.Fatalf("idle codex -> claude switch: %v", err)
	}
	switched, err := store.LoadSession(spawned.SessionID)
	if err != nil || switched.RuntimeRef.Agent != acp.AgentClaude || switched.ModelProvider != acp.AgentClaude || switched.Model != "opus[1m]" || switched.ReasoningEffort != "medium" {
		t.Fatalf("switched session = %+v, %v", switched, err)
	}

	// Same-agent switch when caller passes agent's own name as model_provider.
	if err := manager.SetThreadModel(ctx, spawned.SessionID, acp.SpawnRequest{
		ACPAgent:        acp.AgentClaude,
		ModelProvider:   acp.AgentClaude,
		Model:           "sonnet",
		ReasoningEffort: "low",
	}); err != nil {
		t.Fatalf("idle claude -> claude switch: %v", err)
	}
	sameAgent, err := store.LoadSession(spawned.SessionID)
	if err != nil || sameAgent.Model != "sonnet" || sameAgent.ReasoningEffort != "low" {
		t.Fatalf("same-agent session = %+v, %v", sameAgent, err)
	}

	// Idle switch to an agent with modelMetaKey (grok) also uses switchAgentWithContext.
	if err := manager.SetThreadModel(ctx, spawned.SessionID, acp.SpawnRequest{
		ACPAgent:        acp.AgentGrok,
		Model:           "grok-4.7-build-fast",
		ReasoningEffort: "medium",
	}); err != nil {
		t.Fatalf("idle claude -> grok switch: %v", err)
	}
	grokSession, err := store.LoadSession(spawned.SessionID)
	if err != nil || grokSession.RuntimeRef.Agent != acp.AgentGrok || grokSession.ModelProvider != acp.AgentGrok || grokSession.Model != "grok-4.7-build-fast" {
		t.Fatalf("grok session = %+v, %v", grokSession, err)
	}

	// Running switch back to Claude stages NextAgent cleanly.
	if err := store.StartSessionTurn(spawned.SessionID, storage.Turn{ID: "running-grok"}); err != nil {
		t.Fatal(err)
	}
	if err := manager.SetThreadModel(ctx, spawned.SessionID, acp.SpawnRequest{
		ACPAgent:        acp.AgentClaude,
		Model:           "opus[1m]",
		ReasoningEffort: "medium",
	}); err != nil {
		t.Fatalf("running grok -> claude switch: %v", err)
	}
	staged, err := store.LoadSession(spawned.SessionID)
	if err != nil || staged.Turn == nil || staged.Turn.NextAgent == nil || staged.Turn.NextAgent.Agent != acp.AgentClaude || staged.Turn.NextAgent.Model != "opus[1m]" || staged.Turn.NextAgent.ReasoningEffort != "medium" {
		t.Fatalf("staged session = %+v, %v", staged, err)
	}
}
