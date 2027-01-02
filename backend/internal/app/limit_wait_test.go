package app

import (
	"context"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/failover"
	"github.com/gluonfield/jaz/backend/internal/storage"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

func TestMayWaitOnlyWhereThreadsContinueByThemselves(t *testing.T) {
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	service := failover.NewService(store, nil, nil, nil)
	hook := newAutoFailoverHook(store, service, nil)
	session, err := store.CreateSession(storage.CreateSession{Title: "limit"})
	if err != nil {
		t.Fatal(err)
	}
	if !hook.MayWait(session) || hook.LimitWaits() != service {
		t.Fatal("a plain thread must wait by default")
	}
	child, bot := session, session
	child.ParentID, bot.SourceType = "parent", storage.SourceBot
	if hook.MayWait(child) || hook.MayWait(bot) {
		t.Error("child and bot threads must not continue on their own")
	}
	for name, change := range map[string]func(*failover.RoutingPolicy){
		"suggest":    func(p *failover.RoutingPolicy) { p.Mode = failover.ModeSuggestFallback },
		"manual":     func(p *failover.RoutingPolicy) { p.Mode = failover.ModeManual },
		"stopped":    func(p *failover.RoutingPolicy) { p.Stopped = true },
		"switch off": func(p *failover.RoutingPolicy) { p.ResumeAfterReset = false },
	} {
		policy := failover.DefaultPolicy()
		change(&policy)
		if _, err := service.SavePolicy(policy); err != nil {
			t.Fatal(err)
		}
		if hook.MayWait(session) {
			t.Errorf("%s: may wait", name)
		}
	}
	if _, err := service.SavePolicy(failover.DefaultPolicy()); err != nil {
		t.Fatal(err)
	}
	deploy := storage.Message{Role: "assistant", Blocks: []storage.Block{{Type: storage.BlockTypeTool, ID: "deploy", Name: "exec_command", InputJSON: `{"cmd":"wrangler deploy"}`}}}
	if err := store.AppendMessageRecords(session.ID, deploy); err != nil {
		t.Fatal(err)
	}
	if hook.MayWait(session) {
		t.Error("an operation that must be reconciled must not continue")
	}
	if _, err := service.RefreshOperations(session.ID, failover.TranscriptOperations([]storage.Message{deploy})); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Reconcile(session.ID, "deploy", "done"); err != nil {
		t.Fatal(err)
	}
	if !hook.MayWait(session) {
		t.Error("a reconciled operation no longer blocks")
	}
}

type refusesSupervised struct{ pauseCounter }

func (*refusesSupervised) SwitchAgent(context.Context, string, failover.ModelChoice) error {
	return acp.ErrSupervisedUnsupported
}

// A supervised thread cannot move to an agent that does not ask, so it stays
// where it is and may wait there.
func TestARefusedSupervisedFailoverLeavesTheThreadWaiting(t *testing.T) {
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	hook := newAutoFailoverHook(store, failover.NewService(store, oneProvider{}, nil, &refusesSupervised{}), nil)
	session := storage.Session{ID: "t", Supervised: true, RuntimeRef: &storage.RuntimeRef{Agent: "codex"}}
	prompt, _, notice, handled := hook.TryAutoFailover(context.Background(), session, "usage_limit_reached", true)
	if handled || prompt != "" || !strings.Contains(notice, "supervised") {
		t.Fatalf("handled=%v notice=%q", handled, notice)
	}
	if !hook.MayWait(session) {
		t.Fatal("a refused supervised thread must be able to wait")
	}
}
