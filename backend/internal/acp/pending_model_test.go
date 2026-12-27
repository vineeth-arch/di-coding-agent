package acp_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/log"
	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
	"github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

func newPendingStore(t *testing.T) *sqlite.Store {
	t.Helper()
	store, err := sqlite.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func switchEvents(t *testing.T, store *sqlite.Store, id string) []sessionevents.Event {
	t.Helper()
	events, err := store.LoadSessionEvents(id)
	if err != nil {
		t.Fatal(err)
	}
	var switches []sessionevents.Event
	for _, event := range events {
		if event.Type == sessionevents.TypeAgentSwitch {
			switches = append(switches, event)
		}
	}
	return switches
}

func TestPendingThreadModelIsReplacedCancelledAndCommitted(t *testing.T) {
	store := newPendingStore(t)
	manager := newTwoAgentManager(t, store, t.TempDir())
	ctx := t.Context()
	spawned, err := manager.Spawn(ctx, acp.SpawnRequest{ACPAgent: acp.AgentCodex, Slug: "pending"})
	if err != nil {
		t.Fatal(err)
	}
	id := spawned.SessionID
	if err := store.StartSessionTurn(id, storage.Turn{ID: "current"}); err != nil {
		t.Fatal(err)
	}
	for _, model := range []string{"first", "second"} {
		if err := manager.SetThreadModel(ctx, id, acp.SpawnRequest{ACPAgent: acp.AgentClaude, Model: model}); err != nil {
			t.Fatal(err)
		}
	}
	if s, err := store.LoadSession(id); err != nil || s.PendingAgent == nil || s.PendingAgent.Model != "second" {
		t.Fatalf("later pick must replace the earlier: %+v, %v", s, err)
	}
	// Picking what the thread already runs is how the UI cancels the change.
	if err := manager.SetThreadModel(ctx, id, acp.SpawnRequest{ACPAgent: acp.AgentCodex}); err != nil {
		t.Fatal(err)
	}
	if s, err := store.LoadSession(id); err != nil || s.PendingAgent != nil {
		t.Fatalf("picking the current selection must clear the pending change: %+v, %v", s, err)
	}

	// An interrupted turn takes a pick too.
	if err := store.FinishSessionTurn(id, storage.StatusInterrupted, "", time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	if err := manager.SetThreadModel(ctx, id, acp.SpawnRequest{ACPAgent: acp.AgentClaude, Model: "after-interrupt", HandoverOnly: true}); err != nil {
		t.Fatalf("pick while interrupted: %v", err)
	}
	if s, err := store.LoadSession(id); err != nil || s.PendingAgent == nil || !s.PendingAgent.HandoverOnly || s.RuntimeRef.Agent != acp.AgentCodex {
		t.Fatalf("interrupted pick = %+v, %v", s, err)
	}

	if err := store.UpdateSessionStatus(id, storage.StatusIdle, "", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if err := manager.CommitPendingThreadModel(ctx, id); err != nil {
		t.Fatal(err)
	}
	s, err := store.LoadSession(id)
	if err != nil || s.PendingAgent != nil || s.RuntimeRef.Agent != acp.AgentClaude || s.Model != "after-interrupt" || s.RuntimeRef.SessionID != "" {
		t.Fatalf("committed = %+v, %v", s, err)
	}
	switches := switchEvents(t, store, id)
	if len(switches) == 0 || switches[len(switches)-1].ACP == nil || switches[len(switches)-1].ACP.Origin != "user_model_change" || !switches[len(switches)-1].ACP.HandoverOnly {
		t.Fatalf("switch events = %+v", switches)
	}
	if err := manager.CommitPendingThreadModel(ctx, id); err != nil {
		t.Fatalf("committing with nothing pending: %v", err)
	}
}

func TestUnapplicablePendingModelIsDroppedSoTheTurnStillRuns(t *testing.T) {
	store := newPendingStore(t)
	manager := newTwoAgentManager(t, store, t.TempDir())
	ctx := t.Context()
	spawned, err := manager.Spawn(ctx, acp.SpawnRequest{ACPAgent: acp.AgentCodex, Slug: "dropped"})
	if err != nil {
		t.Fatal(err)
	}
	id := spawned.SessionID
	if err := store.StartSessionTurn(id, storage.Turn{ID: "current"}); err != nil {
		t.Fatal(err)
	}
	// Stored directly: an agent that has gone away since it was picked.
	if err := store.StageThreadModel(ctx, id, storage.AgentSelection{Agent: "vanished", Model: "gone"}); err != nil {
		t.Fatal(err)
	}
	if err := store.FinishSessionTurn(id, storage.StatusIdle, "", time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	if err := manager.CommitPendingThreadModel(ctx, id); err != nil {
		t.Fatalf("an unapplicable pick must not block the next turn: %v", err)
	}
	s, err := store.LoadSession(id)
	if err != nil || s.PendingAgent != nil || s.RuntimeRef.Agent != acp.AgentCodex {
		t.Fatalf("after dropped pick = %+v, %v", s, err)
	}
	switches := switchEvents(t, store, id)
	last := switches[len(switches)-1]
	if last.ACP == nil || last.ACP.Origin != "model_switch_reverted" || !strings.Contains(last.Content, "Couldn't switch to gone") {
		t.Fatalf("notice = %+v", last)
	}
}

func TestLiveModelChangeFallsBackToARestartSwitch(t *testing.T) {
	store := newPendingStore(t)
	manager := newTwoAgentManager(t, store, t.TempDir())
	ctx := t.Context()
	spawned, err := manager.Spawn(ctx, acp.SpawnRequest{ACPAgent: acp.AgentClaude, Slug: "live-fallback"})
	if err != nil {
		t.Fatal(err)
	}
	// The fake agent advertises no model option, so the live change fails.
	if err := manager.SetModel(ctx, spawned.SessionID, "sonnet", ""); err != nil {
		t.Fatalf("SetModel: %v", err)
	}
	s, err := store.LoadSession(spawned.SessionID)
	if err != nil || s.Model != "sonnet" || s.RuntimeRef.Agent != acp.AgentClaude || s.RuntimeRef.SessionID != "" {
		t.Fatalf("session = %+v, %v", s, err)
	}
	switches := switchEvents(t, store, spawned.SessionID)
	if len(switches) != 1 || switches[0].ACP == nil || switches[0].ACP.Origin != "user_model_change" {
		t.Fatalf("expected one preserve-context switch, got %+v", switches)
	}
}

func TestFailedFirstLaunchAfterASwitchRevertsOnceAndRetries(t *testing.T) {
	store := newPendingStore(t)
	working := func() acp.AgentConfig {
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
	broken := working()
	broken.Command = filepath.Join(t.TempDir(), "no-such-model-server")
	manager := acp.NewManager(store, acp.Config{
		Root: t.TempDir(), Workspace: t.TempDir(),
		Agents: map[string]acp.AgentConfig{acp.AgentCodex: working(), acp.AgentClaude: broken},
	}, log.New(io.Discard))
	t.Cleanup(manager.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	spawned, err := manager.Spawn(ctx, acp.SpawnRequest{ACPAgent: acp.AgentCodex, Slug: "revert"})
	if err != nil {
		t.Fatal(err)
	}
	id := spawned.SessionID
	if err := storage.AppendUserMessage(store, id, "prior turn", nil, nil, false); err != nil {
		t.Fatal(err)
	}
	if err := manager.SetThreadModel(ctx, id, acp.SpawnRequest{ACPAgent: acp.AgentClaude, Model: "broken-model"}); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Send(ctx, acp.SendRequest{Session: id, Message: "hello", Completion: acp.CompletionInline}); err != nil {
		t.Fatalf("send after a failed launch must retry on the previous model: %v", err)
	}
	if done, err := manager.Wait(ctx, acp.WaitRequest{Session: id, Timeout: 10 * time.Second}); err != nil || done.State != acp.StateIdle {
		t.Fatalf("turn = %#v, %v", done, err)
	}
	s, err := store.LoadSession(id)
	if err != nil || s.RuntimeRef.Agent != acp.AgentCodex {
		t.Fatalf("thread must be back on codex: %+v, %v", s, err)
	}
	var reverted []sessionevents.Event
	for _, event := range switchEvents(t, store, id) {
		if event.ACP != nil && event.ACP.Origin == "model_switch_reverted" {
			reverted = append(reverted, event)
		}
	}
	if len(reverted) != 1 || !strings.HasPrefix(reverted[0].Content, "Couldn't start broken-model: ") || !strings.HasSuffix(reverted[0].Content, ". Continued on "+acp.AgentCodex+".") {
		t.Fatalf("revert events = %+v", reverted)
	}
}
