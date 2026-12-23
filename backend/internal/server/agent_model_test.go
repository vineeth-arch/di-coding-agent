package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/storage"
	"github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

func TestSessionAgentModelSelectionDuringTurn(t *testing.T) {
	store, err := sqlite.New(t.TempDir())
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
	defer store.Close()
	manager := &fakeACPManager{spawnStore: store}
	server := &Server{Store: store, ACP: manager}
	handler := server.Handler()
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
	idle, err := store.LoadSession(session.ID)
	if err != nil || idle.Model != "opus" || idle.ReasoningEffort != "high" {
		t.Fatalf("idle selection = %+v, %v", idle, err)
	}

	if err := store.StartSessionTurn(session.ID, storage.Turn{}); err != nil {
		t.Fatal(err)
	}
	res := put()
	if res.Code != http.StatusOK {
		t.Fatalf("running switch = %d %s", res.Code, res.Body.String())
	}
	var response struct {
		NextModel *struct {
			Model string `json:"model"`
		} `json:"next_model"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &response); err != nil || response.NextModel == nil || response.NextModel.Model != "opus" {
		t.Fatalf("pending selection = %s, %v", res.Body.String(), err)
	}
	active, err := store.LoadSession(session.ID)
	if err != nil || active.Turn == nil || active.PendingAgent == nil {
		t.Fatalf("pending choice lost: %+v, %v", active, err)
	}
	if err := store.FinishSessionTurn(session.ID, storage.StatusIdle, "", time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	finished, err := store.LoadSession(session.ID)
	if err != nil || finished.Turn != nil || finished.PendingAgent == nil || finished.PendingAgent.Model != "opus" {
		t.Fatalf("finished choice = %+v, %v", finished, err)
	}
}
