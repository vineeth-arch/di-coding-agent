package app

import (
	"context"
	"github.com/gluonfield/jaz/backend/internal/acp"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/failover"
	"github.com/gluonfield/jaz/backend/internal/quota"
	"github.com/gluonfield/jaz/backend/internal/storage"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

func TestAutoFailoverHookShouldAttemptOnRealLimits(t *testing.T) {
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	hook := newAutoFailoverHook(store, failover.NewService(store, nil, nil, nil), nil)
	thread := storage.Session{ID: "t1"}

	if !hook.ShouldAttempt(thread, "You’ve hit your usage limit. Upgrade to Pro or try again later.", true) {
		t.Error("a failed Codex turn at its usage limit must fail over")
	}
	if !hook.ShouldAttempt(thread, "You've hit your limit · resets 3pm", false) {
		t.Error("a Claude reply that is only a limit notice must fail over")
	}
	if hook.ShouldAttempt(thread, "401 unauthorized: invalid_api_key", true) {
		t.Error("an auth error must not fail over")
	}
	if hook.ShouldAttempt(storage.Session{ID: "child", ParentID: "t1"}, "usage_limit_reached", true) {
		t.Error("child threads must not fail over on their own")
	}
}

func TestAutoFailoverAndManualHandoverReadPendingTranscriptTools(t *testing.T) {
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	session, err := store.CreateSession(storage.CreateSession{Title: "Pending deployment"})
	if err != nil {
		t.Fatal(err)
	}
	if err = store.AppendMessageRecords(session.ID, storage.Message{Role: "assistant", Blocks: []storage.Block{{Type: storage.BlockTypeTool, ID: "deploy", Name: "exec_command", InputJSON: `{"cmd":"wrangler deploy"}`}}}); err != nil {
		t.Fatal(err)
	}
	hook := newAutoFailoverHook(store, failover.NewService(store, nil, nil, nil), nil)
	_, _, notice, ok := hook.TryAutoFailover(context.Background(), session, "usage_limit_reached", true)
	if ok || !strings.Contains(notice, "paused") {
		t.Fatalf("auto failover bypassed guard: %v %s", ok, notice)
	}
	if _, err = hook.Handover(context.Background(), session, acp.SpawnRequest{ACPAgent: "claude"}); err == nil || !strings.Contains(err.Error(), "reconciled") {
		t.Fatalf("manual handover bypassed guard: %v", err)
	}
}

func TestManualProviderHandoverIncludesPriorConversation(t *testing.T) {
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	session, err := store.CreateSession(storage.CreateSession{Runtime: storage.RuntimeACP, RuntimeRef: &storage.RuntimeRef{Agent: acp.AgentCodex}})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AppendMessageRecords(session.ID,
		storage.Message{Role: "user", Content: "Add provider switching while preserving context"},
		storage.Message{Role: "assistant", Content: "The existing transcript must remain in this session"},
	); err != nil {
		t.Fatal(err)
	}
	hook := newAutoFailoverHook(store, failover.NewService(store, nil, nil, nil), nil)
	prompt, err := hook.Handover(context.Background(), session, acp.SpawnRequest{ACPAgent: acp.AgentCodex, ModelProvider: "ollama", Model: "local-coder"})
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"Add provider switching while preserving context", "The existing transcript must remain in this session", "prior agent approvals are invalidated"} {
		if !strings.Contains(strings.ToLower(prompt), strings.ToLower(text)) {
			t.Fatalf("handover omitted %q: %s", text, prompt)
		}
	}
}

type fixedAlert quota.AlertLevel

func (a fixedAlert) CachedAlert(string, string) quota.AlertLevel { return quota.AlertLevel(a) }

func TestProactiveHandoffOnlyWhenOptedInAndAtHandoffLevel(t *testing.T) {
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	fo := failover.NewService(store, nil, nil, nil)
	thread := storage.Session{ID: "t1", RuntimeRef: &storage.RuntimeRef{Agent: "claude"}}

	if got := newAutoFailoverHook(store, fo, fixedAlert(quota.AlertHandoff)).LimitApproaching(thread); got != "" {
		t.Fatalf("proactive handoff is off by default, got trigger %q", got)
	}
	policy := fo.Policy()
	policy.ProactiveHandoff = true
	if _, err := fo.SavePolicy(policy); err != nil {
		t.Fatal(err)
	}
	trigger := newAutoFailoverHook(store, fo, fixedAlert(quota.AlertHandoff)).LimitApproaching(thread)
	if trigger == "" || !failover.ClassifyFailure(trigger, 0, "").EligibleFallback {
		t.Fatalf("trigger %q must classify as a quota failover", trigger)
	}
	for _, level := range []quota.AlertLevel{quota.AlertOK, quota.AlertNotice, quota.AlertCheckpoint, quota.AlertUnknown} {
		if got := newAutoFailoverHook(store, fo, fixedAlert(level)).LimitApproaching(thread); got != "" {
			t.Errorf("level %s must not hand off, got %q", level, got)
		}
	}
	child := storage.Session{ID: "c", ParentID: "t1", RuntimeRef: thread.RuntimeRef}
	if got := newAutoFailoverHook(store, fo, fixedAlert(quota.AlertExhausted)).LimitApproaching(child); got != "" {
		t.Errorf("child threads never hand off on their own, got %q", got)
	}
}
