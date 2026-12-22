package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/storage"
	jsonstore "github.com/gluonfield/jaz/backend/internal/storage/json"
	"github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

type modelHandover struct {
	AutoFailover
	handover func(context.Context, storage.Session, acp.SpawnRequest) (string, error)
}

func (h modelHandover) Handover(ctx context.Context, session storage.Session, choice acp.SpawnRequest) (string, error) {
	return h.handover(ctx, session, choice)
}

func TestSessionProviderSwitchHandsContextOver(t *testing.T) {
	for _, target := range []string{"openrouter", "ollama"} {
		t.Run(target, func(t *testing.T) {
			store, err := sqlite.New(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = store.Close() })
			session, err := store.CreateSession(storage.CreateSession{
				Slug: "provider-switch", Runtime: storage.RuntimeACP,
				RuntimeRef: &storage.RuntimeRef{Type: storage.RuntimeACP, Agent: acp.AgentCodex},
			})
			if err != nil {
				t.Fatal(err)
			}
			session.ModelProvider, session.Model = "openai", "original"
			if err := store.SaveSession(session); err != nil {
				t.Fatal(err)
			}
			if err := storage.AppendUserMessage(store, session.ID, "Keep the existing workflow", nil, nil, false); err != nil {
				t.Fatal(err)
			}
			manager := &fakeACPManager{}
			calls := 0
			blocked := true
			hook := modelHandover{handover: func(ctx context.Context, before storage.Session, choice acp.SpawnRequest) (string, error) {
				calls++
				if choice.ModelProvider != target || choice.Model != "target-model" {
					t.Fatalf("handover choice = %+v", choice)
				}
				if blocked {
					return "", errors.New("provider is unavailable")
				}
				_, err := store.SwitchSessionAgent(ctx, before.ID, storage.AgentSelection{Agent: choice.ACPAgent, ModelProvider: choice.ModelProvider, Model: choice.Model})
				if err != nil {
					return "", err
				}
				return "Continue with the existing workflow and prior decisions", nil
			}}
			srv := &Server{Store: store, ACP: manager, AutoFailover: hook}
			put := func() *httptest.ResponseRecorder {
				res := httptest.NewRecorder()
				srv.Handler().ServeHTTP(res, httptest.NewRequest(http.MethodPost, "/v1/sessions/"+session.ID+"/agent/model",
					strings.NewReader(`{"agent":"codex","model_provider":"`+target+`","model":"target-model"}`)))
				return res
			}
			if res := put(); res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), "provider is unavailable") {
				t.Fatalf("failed handover = %d %s", res.Code, res.Body.String())
			}
			unchanged, _ := store.LoadSession(session.ID)
			if unchanged.ModelProvider != "openai" || unchanged.Model != "original" {
				t.Fatal("failed switch changed the session")
			}
			blocked = false
			// Keep the runtime busy so the queued context can be inspected before delivery.
			manager.job = acp.Job{State: acp.StateRunning}
			if res := put(); res.Code != http.StatusOK {
				t.Fatalf("handover = %d %s", res.Code, res.Body.String())
			}
			after, err := store.LoadSession(session.ID)
			if err != nil {
				t.Fatal(err)
			}
			if after.ID != session.ID || after.ModelProvider != target || after.Model != "target-model" {
				t.Fatalf("switched session = %+v", after)
			}
			if len(after.QueuedMessages) != 1 || !strings.Contains(after.QueuedMessages[0].Text, "prior decisions") {
				t.Fatalf("missing continuation context: %+v", after.QueuedMessages)
			}
			messages, err := store.LoadMessageRecords(session.ID)
			if err != nil || len(messages) != 1 || messages[0].Content != "Keep the existing workflow" {
				t.Fatalf("transcript changed: %+v, %v", messages, err)
			}
			if res := put(); res.Code != http.StatusConflict || calls != 2 {
				t.Fatalf("queued turn did not block switch: %d, calls=%d", res.Code, calls)
			}
		})
	}
}

func TestSessionAgentModelSwitchesIdleThreadAndRefusesDuringTurn(t *testing.T) {
	store, err := jsonstore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	session, err := store.CreateSession(storage.CreateSession{
		Slug:       "pick-model",
		Runtime:    storage.RuntimeACP,
		RuntimeRef: &storage.RuntimeRef{Type: storage.RuntimeACP, Agent: acp.AgentClaude},
	})
	if err != nil {
		t.Fatal(err)
	}
	manager := &fakeACPManager{}
	handler := (&Server{Store: store, ACP: manager}).Handler()
	put := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/v1/sessions/"+session.ID+"/agent/model",
			strings.NewReader(`{"agent":"claude","model":"opus","reasoning_effort":"high"}`))
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return res
	}

	if res := put(); res.Code != http.StatusOK {
		t.Fatalf("idle switch status = %d, body = %s", res.Code, res.Body.String())
	}
	manager.mu.Lock()
	choice := manager.modelChoice
	manager.mu.Unlock()
	if choice.ACPAgent != acp.AgentClaude || choice.Model != "opus" || choice.ReasoningEffort != "high" {
		t.Fatalf("model choice = %+v", choice)
	}

	if err := store.StartSessionTurn(session.ID, storage.Turn{}); err != nil {
		t.Fatal(err)
	}
	if res := put(); res.Code != http.StatusConflict {
		t.Fatalf("switch during a turn status = %d, want 409", res.Code)
	}
}
