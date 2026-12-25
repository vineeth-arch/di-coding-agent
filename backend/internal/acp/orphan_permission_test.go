package acp

import (
	"context"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
	jsonstore "github.com/gluonfield/jaz/backend/internal/storage/json"
)

func planPermission(id string) sessionevents.ACPPermission {
	return sessionevents.ACPPermission{
		ID: id, Status: "pending", Content: "1. Do the thing.",
		Options: []sessionevents.ACPPermissionOption{
			{ID: "default", Name: "Yes", Kind: "allow_once"},
			{ID: "plan", Name: "No", Kind: "reject_once"},
		},
	}
}

func newOrphanFixture(t *testing.T) (*Manager, storage.Session) {
	t.Helper()
	store, err := jsonstore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	session, err := store.CreateSession(storage.CreateSession{Slug: "orphans", Runtime: storage.RuntimeACP})
	if err != nil {
		t.Fatal(err)
	}
	manager := NewManager(store, Config{}, nil)
	manager.Events = sessionevents.New()
	return manager, session
}

func TestSweepOrphanPermissionsCancelsNonQuestionRequestsOnce(t *testing.T) {
	manager, session := newOrphanFixture(t)
	plan, tool, answered := planPermission("plan-a"), sessionevents.ACPPermission{ID: "tool-b", Status: "pending"}, planPermission("done-c")
	question := sessionevents.ACPPermission{ID: "question-q", Status: "pending", Questions: []sessionevents.ACPQuestion{{ID: "q", Question: "Which?"}}}
	cancelled := answered
	cancelled.Status = "cancelled"
	request := func(p sessionevents.ACPPermission) sessionevents.Event {
		return sessionevents.Event{Type: "permission_request", Permission: &p}
	}
	if err := manager.store.AppendSessionEvents(session.ID, request(plan), request(tool), request(question), request(answered),
		sessionevents.Event{Type: "permission_response", Permission: &cancelled}); err != nil {
		t.Fatal(err)
	}

	n, err := manager.SweepOrphanPermissions()
	if err != nil || n != 2 {
		t.Fatalf("first sweep = %d, %v", n, err)
	}
	events, err := manager.store.LoadSessionEvents(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]sessionevents.ACPPermission{}
	for _, event := range events[5:] {
		if event.Type != "permission_response" {
			t.Fatalf("unexpected event %#v", event)
		}
		got[event.Permission.ID] = *event.Permission
	}
	if len(got) != 2 || got["plan-a"].Status != "cancelled" || got["plan-a"].Origin != "restart" ||
		got["plan-a"].Content != plan.Content || got["tool-b"].Status != "cancelled" || got["tool-b"].Origin != "restart" {
		t.Fatalf("sweep responses = %#v", got)
	}
	if n, err := manager.SweepOrphanPermissions(); err != nil || n != 0 {
		t.Fatalf("second sweep = %d, %v", n, err)
	}
	if open, err := manager.store.HasOpenQuestion(session.ID); err != nil || !open {
		t.Fatalf("question must stay open: %v, %v", open, err)
	}
}

func TestRestoreTurnResultDropsOrphanedPermissionsButKeepsQuestions(t *testing.T) {
	manager, session := newOrphanFixture(t)
	plan := planPermission("plan-a")
	question := sessionevents.ACPPermission{ID: "question-q", Status: "pending", Questions: []sessionevents.ACPQuestion{{ID: "q", Question: "Which?"}}}
	live := planPermission("plan-live")
	if err := manager.store.AppendSessionEvents(session.ID,
		sessionevents.Event{Type: "permission_request", Permission: &plan},
		sessionevents.Event{Type: "permission_request", Permission: &question},
		sessionevents.Event{Type: "permission_request", Permission: &live}); err != nil {
		t.Fatal(err)
	}
	manager.pendingPermission[live.ID] = &pendingPermission{sessionID: session.ID, request: live}

	restored, err := manager.restoreTurnResult(context.Background(), Job{ID: session.ID})
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, permission := range restored.Permissions {
		ids[permission.ID] = true
	}
	if ids["plan-a"] || !ids["question-q"] || !ids["plan-live"] || len(ids) != 2 {
		t.Fatalf("restored permissions = %#v", restored.Permissions)
	}
}

func TestNewPlanApprovalSupersedesOlderPendingPlan(t *testing.T) {
	manager, session := newOrphanFixture(t)
	job := &jobState{Job: Job{ID: session.ID, ACPAgent: AgentClaude, ACPSession: "acp-session"}}
	manager.jobsByID[session.ID] = job
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	sub := manager.Events.Subscribe(ctx, session.ID)

	first, second := make(chan permissionAnswer, 1), make(chan permissionAnswer, 1)
	go func() { first <- manager.awaitPermissionAnswer(ctx, job, planPermission("plan-1"), nil) }()
	waitPermissionEvent(t, sub, "permission_request", "plan-1")
	go func() { second <- manager.awaitPermissionAnswer(ctx, job, planPermission("plan-2"), nil) }()

	response := waitPermissionEvent(t, sub, "permission_response", "plan-1")
	if response.Permission.Status != "cancelled" || response.Permission.Origin != "superseded" {
		t.Fatalf("first plan response = %#v", response.Permission)
	}
	waitPermissionEvent(t, sub, "permission_request", "plan-2")
	select {
	case <-first:
	case <-ctx.Done():
		t.Fatal("first plan waiter was not released")
	}
	select {
	case answer := <-second:
		t.Fatalf("second plan must stay pending, got %#v", answer)
	case <-time.After(100 * time.Millisecond):
	}
	manager.permissionMu.Lock()
	_, firstOpen := manager.pendingPermission["plan-1"]
	_, secondOpen := manager.pendingPermission["plan-2"]
	manager.permissionMu.Unlock()
	if firstOpen || !secondOpen {
		t.Fatalf("pending after supersede: first=%v second=%v", firstOpen, secondOpen)
	}
	// Release the second waiter before TempDir cleanup; its cancel writes to the store.
	cancel()
	<-second
}

func waitPermissionEvent(t *testing.T, sub <-chan sessionevents.Event, eventType, id string) sessionevents.Event {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case event := <-sub:
			if event.Type == eventType && event.Permission != nil && event.Permission.ID == id {
				return event
			}
		case <-timeout:
			t.Fatalf("timed out waiting for %s %s", eventType, id)
		}
	}
}
