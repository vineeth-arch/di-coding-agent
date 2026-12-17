package app

import (
	"context"
	"github.com/gluonfield/jaz/backend/internal/acp"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/failover"
	"github.com/gluonfield/jaz/backend/internal/storage"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

func TestAutoFailoverHookShouldAttemptOnRealLimits(t *testing.T) {
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	hook := newAutoFailoverHook(store, failover.NewService(store, nil, nil, nil))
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
	hook := newAutoFailoverHook(store, failover.NewService(store, nil, nil, nil))
	_, _, notice, ok := hook.TryAutoFailover(context.Background(), session, "usage_limit_reached", true)
	if ok || !strings.Contains(notice, "paused") {
		t.Fatalf("auto failover bypassed guard: %v %s", ok, notice)
	}
	if _, err = hook.Handover(context.Background(), session, acp.SpawnRequest{ACPAgent: "claude"}); err == nil || !strings.Contains(err.Error(), "reconciled") {
		t.Fatalf("manual handover bypassed guard: %v", err)
	}
}
