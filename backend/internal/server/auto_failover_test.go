package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/failover"
	"github.com/gluonfield/jaz/backend/internal/providershub"
	"github.com/gluonfield/jaz/backend/internal/quota"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/sessionlock"
	"github.com/gluonfield/jaz/backend/internal/storage"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

type fakeFailoverDirectory struct {
	views []providershub.ProviderView
}

func (d fakeFailoverDirectory) List(context.Context) ([]providershub.ProviderView, error) {
	return d.views, nil
}

type fakeFailoverQuota struct {
	snap quota.DashboardSnapshot
}

func (q fakeFailoverQuota) Snapshot(context.Context, bool) quota.DashboardSnapshot {
	return q.snap
}

type testFailoverRuntime struct {
	store  *sqlitestore.Store
	events *sessionevents.Bus
}

func (r testFailoverRuntime) PauseAndQuiesce(context.Context, string) error { return nil }

func (r testFailoverRuntime) AgentFor(providerID string) (string, bool) { return providerID, true }

func (r testFailoverRuntime) SwitchAgent(ctx context.Context, sessionID string, choice failover.ModelChoice) error {
	event, err := r.store.SwitchSessionAgent(ctx, sessionID, storage.AgentSelection{
		Agent:         choice.Agent,
		ModelProvider: choice.Agent,
		Model:         choice.Model,
	})
	if err != nil {
		return err
	}
	if r.events != nil {
		r.events.Publish(event)
	}
	return nil
}

type testAutoFailoverAdapter struct {
	store    *sqlitestore.Store
	failover *failover.Service
}

func (a testAutoFailoverAdapter) ShouldAttempt(session storage.Session, text string, failed bool) bool {
	if session.ParentID != "" || session.SourceType != "" {
		return false
	}
	if session.Turn != nil && session.Turn.NextAgent != nil {
		return false
	}
	if failed {
		return failover.ClassifyFailure(text, 0, "").EligibleFallback
	}
	return failover.IsLimitMessage(text)
}

func (a testAutoFailoverAdapter) TurnSucceeded(sessionID string) { a.failover.ResetHandoffs(sessionID) }

func (a testAutoFailoverAdapter) LimitApproaching(storage.Session) string { return "" }

func (a testAutoFailoverAdapter) Handover(context.Context, storage.Session, acp.SpawnRequest) (string, error) {
	return "", nil
}

func (a testAutoFailoverAdapter) TryAutoFailover(ctx context.Context, session storage.Session, errText string, _ bool) (string, string, string, bool) {
	msgs, _ := a.store.LoadMessageRecords(session.ID)
	conv := make([]failover.ConversationMessage, 0, len(msgs))
	objective := ""
	for _, m := range msgs {
		if m.Content == "" {
			continue
		}
		if objective == "" && m.Role == "user" {
			objective = m.Content
		}
		conv = append(conv, failover.ConversationMessage{Role: m.Role, Content: m.Content})
	}
	res, err := a.failover.ExecuteHandoff(ctx, failover.HandoffRequest{
		SessionID:    session.ID,
		ProjectDir:   session.RuntimeRef.Cwd,
		TriggerError: errText,
		Checkpoint: failover.TaskCheckpoint{
			SessionID:            session.ID,
			OriginalObjective:    objective,
			CurrentProvider:      session.RuntimeRef.Agent,
			ConversationMessages: conv,
			NextAction:           "Continue from failed turn",
		},
	})
	if err != nil || !res.OK || res.SuggestedOnly || res.PausedForReconcile {
		return "", "", "", false
	}
	return res.BoundedContextPrompt, res.SelectedProvider, "", true
}

func TestHandleACPTurnFinishedAutoFailoverSameSession(t *testing.T) {
	root := t.TempDir()
	store, err := sqlitestore.New(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	events := sessionevents.New()
	remCodex := 0.0
	remClaude := 85.0
	fo := failover.NewService(
		store,
		fakeFailoverDirectory{views: []providershub.ProviderView{
			{ID: "codex", Enabled: true, Health: providershub.HealthReady, Mode: providershub.ModeSubscription, ToolCompatible: true},
			{ID: "claude", Enabled: true, Health: providershub.HealthReady, Mode: providershub.ModeSubscription, ToolCompatible: true, DefaultModel: "sonnet"},
		}},
		fakeFailoverQuota{snap: quota.DashboardSnapshot{Providers: []quota.ProviderQuota{
			{Provider: "codex", Session: &quota.WindowQuota{RemainingPercent: &remCodex}},
			{Provider: "claude", Session: &quota.WindowQuota{RemainingPercent: &remClaude}},
		}}},
		testFailoverRuntime{store: store, events: events},
	)

	session, err := store.CreateSession(storage.CreateSession{
		Slug:       "continuity",
		Runtime:    storage.RuntimeACP,
		RuntimeRef: &storage.RuntimeRef{Type: storage.RuntimeACP, Agent: acp.AgentCodex, Cwd: root},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AppendMessageRecords(session.ID, storage.Message{Role: "user", Content: "Build widget safely", FromUser: true, CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if err := store.StartSessionTurn(session.ID, storage.Turn{}); err != nil {
		t.Fatal(err)
	}

	fakeACP := &fakeACPManager{job: acp.Job{ID: session.ID, ACPAgent: acp.AgentCodex, State: acp.StateFailed}}
	srv := &Server{
		Store:        store,
		ACP:          fakeACP,
		Locks:        sessionlock.New(),
		Events:       events,
		AutoFailover: testAutoFailoverAdapter{store: store, failover: fo},
	}

	srv.HandleACPTurnFinished(context.Background(), acp.Job{
		ID:       session.ID,
		Slug:     session.Slug,
		ACPAgent: acp.AgentCodex,
		State:    acp.StateFailed,
		Error:    "You’ve hit your usage limit. Upgrade to Pro or try again later.",
	})

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		fakeACP.mu.Lock()
		calls := fakeACP.internalCalls
		req := fakeACP.internal
		fakeACP.mu.Unlock()
		if calls > 0 {
			updated, loadErr := store.LoadSession(session.ID)
			if loadErr != nil {
				t.Fatal(loadErr)
			}
			if updated.RuntimeRef == nil || updated.RuntimeRef.Agent != acp.AgentClaude {
				t.Fatalf("expected same session switched to claude, got %+v", updated.RuntimeRef)
			}
			if !strings.Contains(req.Message, "Build widget safely") {
				t.Fatalf("expected continuation prompt to include original objective, got %q", req.Message)
			}
			cp, cpErr := fo.LoadCheckpoint(session.ID)
			if cpErr != nil || len(cp.HandoffHistory) != 1 || cp.Controls.SourceAuthority != "invalidated" {
				t.Fatalf("expected persisted checkpoint with invalidated source authority, got %+v (err=%v)", cp, cpErr)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for automatic in-session failover continuation")
}

func TestHandleACPTurnFinishedAuthErrorDoesNotFailover(t *testing.T) {
	root := t.TempDir()
	store, err := sqlitestore.New(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	remClaude := 90.0
	fo := failover.NewService(
		store,
		fakeFailoverDirectory{views: []providershub.ProviderView{
			{ID: "claude", Enabled: true, Health: providershub.HealthReady, Mode: providershub.ModeSubscription, ToolCompatible: true},
		}},
		fakeFailoverQuota{snap: quota.DashboardSnapshot{Providers: []quota.ProviderQuota{
			{Provider: "claude", Session: &quota.WindowQuota{RemainingPercent: &remClaude}},
		}}},
		testFailoverRuntime{store: store},
	)
	session, err := store.CreateSession(storage.CreateSession{
		Slug:       "auth-stop",
		Runtime:    storage.RuntimeACP,
		RuntimeRef: &storage.RuntimeRef{Type: storage.RuntimeACP, Agent: acp.AgentCodex, Cwd: root},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StartSessionTurn(session.ID, storage.Turn{}); err != nil {
		t.Fatal(err)
	}

	fakeACP := &fakeACPManager{job: acp.Job{ID: session.ID, ACPAgent: acp.AgentCodex, State: acp.StateFailed}}
	srv := &Server{
		Store:        store,
		ACP:          fakeACP,
		Locks:        sessionlock.New(),
		AutoFailover: testAutoFailoverAdapter{store: store, failover: fo},
	}
	srv.HandleACPTurnFinished(context.Background(), acp.Job{
		ID:       session.ID,
		Slug:     session.Slug,
		ACPAgent: acp.AgentCodex,
		State:    acp.StateFailed,
		Error:    "401 unauthorized: invalid_api_key",
	})

	time.Sleep(80 * time.Millisecond)
	fakeACP.mu.Lock()
	calls := fakeACP.internalCalls
	fakeACP.mu.Unlock()
	if calls != 0 {
		t.Fatalf("auth error must not trigger automatic failover, got %d continuation calls", calls)
	}
	updated, err := store.LoadSession(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.RuntimeRef == nil || updated.RuntimeRef.Agent != acp.AgentCodex {
		t.Fatalf("expected agent unchanged on auth error, got %+v", updated.RuntimeRef)
	}
}

func TestHandleACPTurnFinishedLimitReplyFailsOver(t *testing.T) {
	root := t.TempDir()
	store, err := sqlitestore.New(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	remCodex := 70.0
	fo := failover.NewService(
		store,
		fakeFailoverDirectory{views: []providershub.ProviderView{
			{ID: "codex", Enabled: true, Health: providershub.HealthReady, Mode: providershub.ModeSubscription, ToolCompatible: true},
		}},
		fakeFailoverQuota{snap: quota.DashboardSnapshot{Providers: []quota.ProviderQuota{
			{Provider: "codex", Session: &quota.WindowQuota{RemainingPercent: &remCodex}},
		}}},
		testFailoverRuntime{store: store},
	)
	session, err := store.CreateSession(storage.CreateSession{
		Slug:       "claude-limit",
		Runtime:    storage.RuntimeACP,
		RuntimeRef: &storage.RuntimeRef{Type: storage.RuntimeACP, Agent: acp.AgentClaude, Cwd: root},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AppendMessageRecords(session.ID, storage.Message{Role: "user", Content: "Refactor billing", FromUser: true, CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	fakeACP := &fakeACPManager{job: acp.Job{ID: session.ID, ACPAgent: acp.AgentClaude, State: acp.StateIdle}}
	srv := &Server{Store: store, ACP: fakeACP, Locks: sessionlock.New(), AutoFailover: testAutoFailoverAdapter{store: store, failover: fo}}
	srv.HandleACPTurnFinished(context.Background(), acp.Job{
		ID:       session.ID,
		Slug:     session.Slug,
		ACPAgent: acp.AgentClaude,
		State:    acp.StateIdle,
		Reply:    "You've hit your limit · resets 3pm (Asia/Calcutta)",
	})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		updated, err := store.LoadSession(session.ID)
		if err != nil {
			t.Fatal(err)
		}
		if updated.RuntimeRef != nil && updated.RuntimeRef.Agent == acp.AgentCodex {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("a Claude limit notice in a normal reply did not move the thread to Codex")
}
