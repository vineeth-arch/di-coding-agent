package providershub

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/provider"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

type memSettingStore struct {
	data map[string]storage.Setting
}

func (m *memSettingStore) LoadSetting(ns, key string) (storage.Setting, error) {
	v, ok := m.data[ns+"/"+key]
	if !ok {
		return storage.Setting{}, storage.ErrSettingNotFound
	}
	return v, nil
}

func (m *memSettingStore) SaveSetting(ns, key string, val json.RawMessage) (storage.Setting, error) {
	if m.data == nil {
		m.data = map[string]storage.Setting{}
	}
	s := storage.Setting{Namespace: ns, Key: key, Value: val}
	m.data[ns+"/"+key] = s
	return s, nil
}

func (m *memSettingStore) DeleteSetting(ns, key string) error {
	delete(m.data, ns+"/"+key)
	return nil
}

func (m *memSettingStore) ListSettings(string) ([]storage.Setting, error) {
	return nil, nil
}

type fakeACPInspector struct{}

func (fakeACPInspector) Agents() []string {
	return []string{acp.AgentCodex, acp.AgentOpenCode}
}

func (fakeACPInspector) AgentConfig(name string) (acp.AgentConfig, bool, error) {
	return acp.AgentConfig{Command: name}, true, nil
}

func (fakeACPInspector) DiscoverModels(context.Context, string) (acp.AgentModelCatalog, error) {
	return acp.AgentModelCatalog{DefaultModel: "default-model", Models: []acp.AgentModel{{Value: "default-model", Label: "Default"}}}, nil
}

type staticProviderSource struct {
	configs map[string]provider.ModelProviderConfig
}

func (s staticProviderSource) Providers() map[string]provider.ModelProviderConfig {
	return s.configs
}

func (s staticProviderSource) Reload() error { return nil }

func TestPaidAPIDisabledByDefaultAndOptInPersists(t *testing.T) {
	store := &memSettingStore{}
	svc := NewService(t.TempDir(), fakeACPInspector{}, nil, staticProviderSource{}, store)

	if svc.PaidAPIAllowed(provider.ProviderOpenAI) {
		t.Fatal("expected paid API disabled by default")
	}

	views, err := svc.List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	var foundOpenAI bool
	for _, v := range views {
		if v.ID == provider.ProviderOpenAI {
			foundOpenAI = true
			if v.PaidAPIEnabled || v.Health != HealthDisabled {
				t.Fatalf("expected openai paid API disabled by default, got %+v", v)
			}
		}
	}
	if !foundOpenAI {
		t.Fatal("expected openai in provider views")
	}

	if _, err := svc.SetPolicy(ProviderPolicy{ID: provider.ProviderOpenAI, Enabled: true, PaidAPIEnabled: true, PreferredOrder: 1}); err != nil {
		t.Fatalf("SetPolicy: %v", err)
	}
	if !svc.PaidAPIAllowed(provider.ProviderOpenAI) {
		t.Fatal("expected paid API enabled after explicit opt-in")
	}
}

func TestLocalModelDiscoveryAndToolCapabilities(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"qwen2.5-coder:7b","context_length":32768},{"id":"phi3:3b","context_length":4096}]}`))
		case "/api/show":
			_, _ = w.Write([]byte(`{"capabilities":["completion","tools"]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := NewService(t.TempDir(), nil, nil, staticProviderSource{
		configs: map[string]provider.ModelProviderConfig{
			provider.ProviderOllama: {Type: "openai-compatible", BaseURL: srv.URL + "/v1"},
		},
	}, &memSettingStore{})

	res, err := svc.TestConnection(context.Background(), provider.ProviderOllama)
	if err != nil {
		t.Fatalf("TestConnection: %v", err)
	}
	if !res.OK || res.ModelsFound != 2 {
		t.Fatalf("unexpected connection test result: %+v", res)
	}

	views, err := svc.List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	for _, v := range views {
		if v.ID == provider.ProviderOllama {
			if !v.ToolCompatible || v.ConcurrencyWarning == "" {
				t.Fatalf("expected tool compatibility and 24GB warning on ollama: %+v", v)
			}
			return
		}
	}
	t.Fatal("ollama view not found")
}
