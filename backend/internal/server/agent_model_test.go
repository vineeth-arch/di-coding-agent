package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/storage"
	jsonstore "github.com/gluonfield/jaz/backend/internal/storage/json"
)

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
