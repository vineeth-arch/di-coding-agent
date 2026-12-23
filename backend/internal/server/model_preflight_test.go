package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/modelcatalog"
	"github.com/gluonfield/jaz/backend/internal/provider"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

type preflightACP struct {
	*fakeACPManager
	provider string
}

func (p preflightACP) ResolveNextThreadModel(_ context.Context, _ storage.Session, choice acp.SpawnRequest) (storage.AgentSelection, error) {
	return storage.AgentSelection{Agent: choice.ACPAgent, ModelProvider: p.provider, Model: choice.Model}, nil
}

func closedServerURL() string {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := srv.URL
	srv.Close()
	return url
}

func TestPreflightOllamaDownReturnsFix(t *testing.T) {
	url := closedServerURL()
	providers := provider.StaticSource(map[string]provider.ModelProviderConfig{
		provider.ProviderOllama: {BaseURL: url + "/v1"},
	})
	server := &Server{
		ACP:          preflightACP{fakeACPManager: &fakeACPManager{}, provider: provider.ProviderOllama},
		Providers:    providers,
		ModelCatalog: modelcatalog.NewService(providers),
	}
	session := storage.Session{ID: "s1", RuntimeRef: &storage.RuntimeRef{Agent: acp.AgentClaude}}
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"model":"llama3","model_provider":"ollama"}`))
	res := httptest.NewRecorder()
	server.handleSessionAgentModelPreflight(res, req, session)
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", res.Code, res.Body.String())
	}
	var got modelPreflightResult
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.OK || got.Reachable || got.Provider != provider.ProviderOllama {
		t.Fatalf("result = %+v", got)
	}
	if !strings.HasPrefix(got.Reason, "Ollama isn't running at "+url) || !strings.Contains(got.Fix, "ollama serve") {
		t.Fatalf("result = %+v", got)
	}
}

func TestPreflightOllamaMissingModel(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/show" {
			_, _ = w.Write([]byte(`{}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"llama3:latest"}]}`))
	}))
	defer upstream.Close()
	providers := provider.StaticSource(map[string]provider.ModelProviderConfig{
		provider.ProviderOllama: {BaseURL: upstream.URL + "/v1"},
	})
	server := &Server{
		ACP:          preflightACP{fakeACPManager: &fakeACPManager{}, provider: provider.ProviderOllama},
		Providers:    providers,
		ModelCatalog: modelcatalog.NewService(providers),
	}
	session := storage.Session{ID: "s1", RuntimeRef: &storage.RuntimeRef{Agent: acp.AgentClaude}}
	if got := server.preflightAgentModel(context.Background(), session, acp.SpawnRequest{Model: "llama3"}); !got.OK {
		t.Fatalf("installed model: %+v", got)
	}
	got := server.preflightAgentModel(context.Background(), session, acp.SpawnRequest{Model: "qwen3"})
	if got.OK || got.Fix != "Run `ollama pull qwen3`." {
		t.Fatalf("missing model: %+v", got)
	}
}

func TestPreflightCodexOnOpenAIUsesItsOwnSignIn(t *testing.T) {
	// No OpenAI API key configured: Codex signs in with ChatGPT instead.
	providers := provider.StaticSource(map[string]provider.ModelProviderConfig{provider.ProviderOpenAI: {}})
	server := &Server{
		ACP:          preflightACP{fakeACPManager: &fakeACPManager{}, provider: provider.ProviderOpenAI},
		Providers:    providers,
		ModelCatalog: modelcatalog.NewService(providers),
	}
	session := storage.Session{ID: "s1", RuntimeRef: &storage.RuntimeRef{Agent: acp.AgentCodex}}
	got := server.preflightAgentModel(context.Background(), session, acp.SpawnRequest{ACPAgent: acp.AgentCodex, Model: "gpt-6.3-astra", ModelProvider: provider.ProviderOpenAI})
	if !got.OK {
		t.Fatalf("Codex on OpenAI must not need an API key: %+v", got)
	}
}

func TestPreflightIsARoutedSessionAction(t *testing.T) {
	if !knownSessionAction("agent/model/preflight") {
		t.Fatal("POST /v1/sessions/{id}/agent/model/preflight is not routed; the picker would treat the 404 as ready")
	}
}
