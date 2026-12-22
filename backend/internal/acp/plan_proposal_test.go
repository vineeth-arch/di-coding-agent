package acp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	acpschema "github.com/gluonfield/acp-transport/acp"
	"github.com/gluonfield/acp-transport/jsonrpc"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
	jsonstore "github.com/gluonfield/jaz/backend/internal/storage/json"
)

type planTurnFixture struct {
	manager *Manager
	job     *jobState
	done    chan struct{}
	ctx     context.Context
	events  <-chan sessionevents.Event
}

func TestAntigravityArtifactProposalIncludesDocument(t *testing.T) {
	for _, stale := range []bool{false, true} {
		t.Run(map[bool]string{false: "current", true: "stale"}[stale], func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			f := newPlanTurnFixture(t, AgentAntigravity)
			dir := filepath.Join(home, ".gemini", "antigravity-cli", "brain", f.job.ACPSession)
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			const document = "# Proposed changes\n\n1. Inspect the app.\n2. Fix approval.\n"
			if err := os.WriteFile(filepath.Join(dir, "implementation_plan.md"), []byte(document), 0o600); err != nil {
				t.Fatal(err)
			}
			metadata := filepath.Join(dir, "implementation_plan.md.metadata.json")
			if err := os.WriteFile(metadata, []byte(`{"summary":"Short summary","requestFeedback":true}`), 0o600); err != nil {
				t.Fatal(err)
			}
			if stale {
				old := time.Now().Add(-time.Hour)
				if err := os.Chtimes(metadata, old, old); err != nil {
					t.Fatal(err)
				}
			}
			f.job.setState(StateIdle, StopReasonEndTurn, "")
			f.manager.finishTurn(f.done, f.job)
			if stale {
				assertNoEvent(t, f.events)
				return
			}
			event := receiveEvent(t, f.events)
			if event.Type != "proposed_plan" || event.Plan == nil || !event.Plan.AwaitingApproval || event.Plan.Explanation != document {
				t.Fatalf("proposal = %#v", event)
			}
			stored, err := f.manager.store.LoadSessionEvents(f.job.ID)
			if err != nil || len(stored) != 1 || stored[0].Plan == nil || stored[0].Plan.Explanation != document {
				t.Fatalf("persisted proposal = %#v, %v", stored, err)
			}
		})
	}
}

func TestPlanPermissionWithoutInlinePlanWaitsForDecision(t *testing.T) {
	f := newPlanTurnFixture(t, AgentAntigravity)
	result := make(chan json.RawMessage, 1)
	go func() {
		raw, _ := f.manager.handleJSONRPC(f.ctx, jsonrpc.Request{
			Method: acpschema.ClientMethodSessionRequestPermission,
			Params: json.RawMessage(`{"sessionId":"acp-session","toolCall":{"toolCallId":"plan-review","kind":"switch_mode","title":"Review implementation plan","content":[{"type":"content","content":{"type":"text","text":"Inspect, then fix approval."}}]},"options":[{"optionId":"approve","name":"Approve","kind":"allow_once"},{"optionId":"deny","name":"Deny","kind":"reject_once"}]}`),
		})
		result <- raw
	}()
	event := receiveEvent(t, f.events)
	if event.Type != "permission_request" || event.Permission == nil || event.Permission.Content != "Inspect, then fix approval." {
		t.Fatalf("plan review = %#v", event)
	}
	select {
	case raw := <-result:
		t.Fatalf("plan was automatically answered: %s", raw)
	default:
	}
	if err := f.manager.AnswerInteractive(f.ctx, InteractiveAnswer{Session: f.job.ID, RequestID: event.Permission.ID, OptionID: "deny"}); err != nil {
		t.Fatal(err)
	}
	select {
	case raw := <-result:
		if !strings.Contains(string(raw), `"optionId":"deny"`) {
			t.Fatalf("decision = %s", raw)
		}
	case <-f.ctx.Done():
		t.Fatal(f.ctx.Err())
	}
}

func newPlanTurnFixture(t *testing.T, agent string) planTurnFixture {
	t.Helper()
	store, err := jsonstore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	session, err := store.CreateSession(storage.CreateSession{Slug: "plan-turn", Runtime: storage.RuntimeACP})
	if err != nil {
		t.Fatal(err)
	}
	events := sessionevents.New()
	manager := NewManager(store, Config{}, nil)
	manager.Events = events
	job := &jobState{
		Job: Job{
			ID:         session.ID,
			ACPAgent:   agent,
			ACPSession: "acp-session",
			Cwd:        t.TempDir(),
		},
		toolByID: map[string]sessionevents.ACPToolCall{},
	}
	manager.jobsByID[session.ID] = job
	manager.jobsByACP["acp-session"] = job
	done := job.startTurn(CompletionInline, true, false)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return planTurnFixture{manager: manager, job: job, done: done, ctx: ctx, events: events.Subscribe(ctx, session.ID)}
}

func (f planTurnFixture) update(t *testing.T, update map[string]any) {
	t.Helper()
	_, rpcErr := f.manager.handleJSONRPC(f.ctx, jsonrpc.Request{
		Method: acpschema.ClientMethodSessionUpdate,
		Params: mustJSON(t, map[string]any{
			"sessionId": "acp-session",
			"update":    update,
		}),
	})
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
}

func (f planTurnFixture) finish() {
	f.job.setState(StateIdle, "", "")
	f.manager.finishTurn(f.done, f.job)
}

func TestCodexPlanRequestedTextStreamsWithoutBecomingProposedPlan(t *testing.T) {
	f := newPlanTurnFixture(t, AgentCodex)

	f.update(t, map[string]any{
		"sessionUpdate": "agent_message_chunk",
		"messageId":     "codex-plan-proposal",
		"content": map[string]any{
			"type": "text",
			"text": "Proposed plan:\n- Inspect the current app structure.\n- Build the dinosaur page.\n- Run the relevant checks.",
		},
	})
	event := receiveEvent(t, f.events)
	if event.Type != "acp_message" || event.Content != "Proposed plan:\n- Inspect the current app structure.\n- Build the dinosaur page.\n- Run the relevant checks." {
		t.Fatalf("message event = %#v", event)
	}

	f.finish()
	assertNoEvent(t, f.events)
}

func TestCodexPlanRequestedTextPrecedesClarifyingQuestion(t *testing.T) {
	f := newPlanTurnFixture(t, AgentCodex)

	f.update(t, map[string]any{
		"sessionUpdate": "agent_message_chunk",
		"messageId":     "codex-plan-preamble",
		"content": map[string]any{
			"type": "text",
			"text": "I’ll first check what’s in the current workspace so the plan fits the actual project shape.",
		},
	})
	f.manager.publishPermission(f.job, sessionevents.ACPPermission{
		ID:     "question",
		Title:  "Clarifying question",
		Status: "pending",
	}, "permission_request")

	message := receiveEvent(t, f.events)
	if message.Type != "acp_message" || message.Content != "I’ll first check what’s in the current workspace so the plan fits the actual project shape." {
		t.Fatalf("message event = %#v", message)
	}
	question := receiveEvent(t, f.events)
	if question.Type != "permission_request" || question.Permission == nil || question.Permission.ID != "question" {
		t.Fatalf("permission event = %#v", question)
	}

	f.finish()
	assertNoEvent(t, f.events)
}

func TestPlanRequestedUntypedDocumentDoesNotBecomeProposedPlan(t *testing.T) {
	f := newPlanTurnFixture(t, AgentCodex)

	f.update(t, map[string]any{
		"sessionUpdate": "plan",
		"entries":       []map[string]any{{"content": "# Plan\n\n- Untyped draft", "status": "completed"}},
	})
	assertNoEvent(t, f.events)

	f.finish()
	assertNoEvent(t, f.events)
}

func TestPlanRequestedDocumentShapedProgressDoesNotBecomeProposedPlan(t *testing.T) {
	for _, test := range []struct {
		name    string
		content string
	}{
		{name: "multiline", content: "Inspect the project\nwhile preserving the current transport contract."},
		{name: "long", content: strings.Repeat("Inspect the existing transport contract. ", 10)},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newPlanTurnFixture(t, AgentCodex)
			f.update(t, map[string]any{
				"sessionUpdate": "plan",
				"entries":       []map[string]any{{"content": test.content, "status": "in_progress"}},
			})
			assertNoEvent(t, f.events)

			f.finish()
			assertNoEvent(t, f.events)
		})
	}
}

// Claude surfaces plan approval inline via the ExitPlanMode permission, so it
// streams its plan and implementation text live rather than buffering the turn
// for a synthesized proposed_plan.
func TestClaudePlanRequestedStreamsAssistantTextLive(t *testing.T) {
	f := newPlanTurnFixture(t, AgentClaude)

	f.update(t, map[string]any{
		"sessionUpdate": "agent_message_chunk",
		"messageId":     "claude-plan-text",
		"content":       map[string]any{"type": "text", "text": "Here is the plan I propose."},
	})
	event := receiveEvent(t, f.events)
	if event.Type != "acp_message" || event.Content != "Here is the plan I propose." {
		t.Fatalf("expected live acp_message during claude plan turn, got %#v", event)
	}
}

func TestPlanApprovalAndDenialClearTurnPlan(t *testing.T) {
	options := []sessionevents.ACPPermissionOption{
		{ID: "bypassPermissions", Name: "Bypass permissions", Kind: "allow_always"},
		{ID: "acceptEdits", Name: "Accept edits", Kind: "allow_once"},
		{ID: "plan", Name: "Deny", Kind: "reject_once"},
	}

	setupPending := func(t *testing.T, f planTurnFixture, requestID string) chan permissionAnswer {
		t.Helper()
		if err := f.manager.store.StartSessionTurn(f.job.ID, storage.Turn{
			PlanRequested: true,
		}); err != nil {
			t.Fatal(err)
		}
		published := make(chan struct{})
		close(published)
		answerCh := make(chan permissionAnswer, 1)
		f.manager.permissionMu.Lock()
		f.manager.pendingPermission[requestID] = &pendingPermission{
			sessionID: f.job.ID,
			request: sessionevents.ACPPermission{
				ID:        requestID,
				SessionID: f.job.ID,
				Title:     "Approve plan",
				Status:    "pending",
				Options:   options,
			},
			answer:    answerCh,
			published: published,
		}
		f.manager.permissionMu.Unlock()
		return answerCh
	}

	t.Run("explicit approval clears turn plan", func(t *testing.T) {
		f := newPlanTurnFixture(t, AgentClaude)
		answerCh := setupPending(t, f, "perm-approve")

		if err := f.manager.AnswerInteractive(f.ctx, InteractiveAnswer{
			Session:   f.job.ID,
			RequestID: "perm-approve",
			OptionID:  "acceptEdits",
		}); err != nil {
			t.Fatalf("AnswerInteractive failed: %v", err)
		}

		ans := <-answerCh
		if ans.OptionID != "acceptEdits" {
			t.Fatalf("expected option acceptEdits, got %q", ans.OptionID)
		}
		f.job.mu.RLock()
		planRequested := f.job.turn.planRequested
		f.job.mu.RUnlock()
		if planRequested {
			t.Fatal("expected job.turn.planRequested to be false after approval")
		}
		session, err := f.manager.store.LoadSession(f.job.ID)
		if err != nil {
			t.Fatal(err)
		}
		if session.Turn != nil && session.Turn.PlanRequested {
			t.Fatal("expected stored turn PlanRequested to be cleared after approval")
		}
	})

	t.Run("explicit denial clears turn plan", func(t *testing.T) {
		f := newPlanTurnFixture(t, AgentClaude)
		answerCh := setupPending(t, f, "perm-deny")

		if err := f.manager.AnswerInteractive(f.ctx, InteractiveAnswer{
			Session:       f.job.ID,
			RequestID:     "perm-deny",
			OptionID:      "plan",
			Text:          "",
			PlanRequested: false,
		}); err != nil {
			t.Fatalf("AnswerInteractive failed: %v", err)
		}

		ans := <-answerCh
		if ans.OptionID != "plan" {
			t.Fatalf("expected option plan, got %q", ans.OptionID)
		}
		f.job.mu.RLock()
		planRequested := f.job.turn.planRequested
		f.job.mu.RUnlock()
		if planRequested {
			t.Fatal("expected job.turn.planRequested to be false after explicit denial")
		}
		session, err := f.manager.store.LoadSession(f.job.ID)
		if err != nil {
			t.Fatal(err)
		}
		if session.Turn != nil && session.Turn.PlanRequested {
			t.Fatal("expected stored turn PlanRequested to be cleared after explicit denial")
		}
	})

	t.Run("revision with prompt keeps turn plan", func(t *testing.T) {
		f := newPlanTurnFixture(t, AgentClaude)
		answerCh := setupPending(t, f, "perm-revise")

		if err := f.manager.AnswerInteractive(f.ctx, InteractiveAnswer{
			Session:       f.job.ID,
			RequestID:     "perm-revise",
			OptionID:      "plan",
			Text:          "Add unit tests to step 2",
			PlanRequested: true,
		}); err != nil {
			t.Fatalf("AnswerInteractive failed: %v", err)
		}

		ans := <-answerCh
		if ans.OptionID != "plan" {
			t.Fatalf("expected option plan, got %q", ans.OptionID)
		}
		f.job.mu.RLock()
		planRequested := f.job.turn.planRequested
		f.job.mu.RUnlock()
		if !planRequested {
			t.Fatal("expected job.turn.planRequested to remain true during revision")
		}
		session, err := f.manager.store.LoadSession(f.job.ID)
		if err != nil {
			t.Fatal(err)
		}
		if session.Turn == nil || !session.Turn.PlanRequested {
			t.Fatal("expected stored turn PlanRequested to remain true during revision")
		}
	})
}

func receiveEvent(t *testing.T, ch <-chan sessionevents.Event) sessionevents.Event {
	t.Helper()
	select {
	case event := <-ch:
		return event
	case <-time.After(time.Second):
		t.Fatal("no event published")
	}
	return sessionevents.Event{}
}

func assertNoEvent(t *testing.T, ch <-chan sessionevents.Event) {
	t.Helper()
	select {
	case event := <-ch:
		t.Fatalf("unexpected event %#v", event)
	default:
	}
}
