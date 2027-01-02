package providershub

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/provider"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

type brokenStore struct{ memSettingStore }

func (*brokenStore) LoadSetting(string, string) (storage.Setting, error) {
	return storage.Setting{}, errors.New("disk I/O error")
}

func TestAllowLaunchBlocksPaidUseUntilTheSwitchIsOn(t *testing.T) {
	source := staticProviderSource{configs: map[string]provider.ModelProviderConfig{
		"relay": {Type: "openai-compatible", BaseURL: "https://relay.example.com/v1", APIKey: "fake"},
	}}
	newService := func(store storage.SettingsStorage) *Service {
		return NewService(t.TempDir(), nil, nil, source, store)
	}
	key := func(agent string) acp.LaunchIdentity {
		return acp.LaunchIdentity{Agent: agent, AuthKind: acp.AuthKindAPIKey}
	}
	viaProvider := func(id string) acp.LaunchIdentity {
		return acp.LaunchIdentity{Agent: acp.AgentOpenCode, ModelProvider: id}
	}
	paid := map[string]acp.LaunchIdentity{}
	for _, agent := range []string{
		acp.AgentCodex, acp.AgentClaude, acp.AgentKimi, acp.AgentGrok, acp.AgentOpenCode,
		acp.AgentAntigravity, acp.AgentMuse, acp.AgentCopilot, acp.AgentMicrosoftCopilot,
	} {
		paid[agent] = key(agent)
		svc := newService(&memSettingStore{})
		if err := svc.AllowLaunch(acp.LaunchIdentity{Agent: agent}); err != nil {
			t.Errorf("%s with an unknown login and no paid provider: %v", agent, err)
		}
		if err := svc.AllowLaunch(acp.LaunchIdentity{Agent: agent, AuthKind: acp.AuthKindOAuth}); err != nil {
			t.Errorf("%s subscription: %v", agent, err)
		}
	}
	for _, id := range []string{"openrouter", "openai", "deepseek", "relay", "unlisted"} {
		paid[id] = viaProvider(id)
	}
	for id, launch := range paid {
		store := &memSettingStore{}
		svc := newService(store)
		err := svc.AllowLaunch(launch)
		if err == nil || !strings.Contains(err.Error(), "Settings > Model Providers") || !strings.Contains(err.Error(), "("+id+")") {
			t.Errorf("%s while off: %v", id, err)
			continue
		}
		if _, err := svc.SetPolicy(ProviderPolicy{ID: id, Enabled: true, PaidAPIEnabled: true}); err != nil {
			t.Fatal(err)
		}
		if err := svc.AllowLaunch(launch); err != nil {
			t.Errorf("%s after the user turned it on: %v", id, err)
		}
		if err := newService(&brokenStore{}).AllowLaunch(launch); err == nil {
			t.Errorf("%s allowed while the saved policy cannot be read", id)
		}
		corrupt := &memSettingStore{}
		_, _ = corrupt.SaveSetting(policyNamespace, policyKey, json.RawMessage(`{`))
		if err := newService(corrupt).AllowLaunch(launch); err == nil {
			t.Errorf("%s allowed while the saved policy is corrupt", id)
		}
	}
	local := acp.LaunchIdentity{Agent: acp.AgentOpenCode, ModelProvider: "ollama", AuthKind: acp.AuthKindAPIKey, Local: true}
	if err := newService(&brokenStore{}).AllowLaunch(local); err != nil {
		t.Errorf("local provider: %v", err)
	}
	if err := newService(&memSettingStore{}).AllowLaunch(acp.LaunchIdentity{}); err == nil {
		t.Error("an unidentified launch must be blocked")
	}
}

func TestPaidSwitchFromConfigCountsAndSaveNeverOverwritesUnreadPolicies(t *testing.T) {
	source := staticProviderSource{configs: map[string]provider.ModelProviderConfig{
		"openrouter": {PaidAPIEnabled: true},
	}}
	if !NewService(t.TempDir(), nil, nil, source, &memSettingStore{}).PaidAPIAllowed("openrouter") {
		t.Error("the config file's paid_api_enabled switch was ignored")
	}
	if _, err := NewService(t.TempDir(), nil, nil, source, &brokenStore{}).SetPolicy(ProviderPolicy{ID: "openai"}); err == nil {
		t.Error("a save over unreadable policies would drop them")
	}
}

type agentConfigs struct {
	fakeACPInspector
	catalog acp.AgentCatalog
}

func (a agentConfigs) Agents() []string { return a.catalog.Names() }

func (a agentConfigs) AgentConfig(name string) (acp.AgentConfig, bool, error) {
	return a.catalog.AgentConfig(name)
}

func view(t *testing.T, svc *Service, id string) ProviderView {
	t.Helper()
	views, err := svc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range views {
		if v.ID == id {
			return v
		}
	}
	t.Fatalf("no %s view", id)
	return ProviderView{}
}

func TestViewsNeverCallPaidUseASubscriptionOrALocalRuntime(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	t.Setenv("JAZ_ACP_CLAUDE_API_KEY", "fake")
	root := t.TempDir()
	codexHome := filepath.Join(root, "acp", "codex-home")
	if err := os.MkdirAll(codexHome, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codexHome, "auth.json"), []byte(`{"auth_mode":"apikey","OPENAI_API_KEY":"fake"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	catalog := acp.BuiltinAgents()
	store := &memSettingStore{}
	svc := NewService(root, agentConfigs{catalog: catalog}, nil, staticProviderSource{}, store)

	for _, id := range []string{acp.AgentClaude, acp.AgentCodex, acp.AgentOpenCode} {
		if v := view(t, svc, id); !v.PaidAPI || v.Mode != ModePaidAPI || v.PaidAPIEnabled {
			t.Errorf("%s: paid=%v mode=%s enabled=%v", id, v.PaidAPI, v.Mode, v.PaidAPIEnabled)
		}
	}

	// The OpenCode card's switch is the switch of the provider that bills.
	if _, err := svc.SetPolicy(ProviderPolicy{ID: acp.AgentOpenCode, Enabled: true, PaidAPIEnabled: true}); err != nil {
		t.Fatal(err)
	}
	launch := acp.LaunchIdentity{Agent: acp.AgentOpenCode, ModelProvider: provider.ProviderOpenRouter}
	if err := svc.AllowLaunch(launch); err != nil {
		t.Errorf("after ticking the OpenCode card: %v", err)
	}
	if !view(t, svc, acp.AgentOpenCode).PaidAPIEnabled || !view(t, svc, provider.ProviderOpenRouter).PaidAPIEnabled {
		t.Error("the OpenCode and OpenRouter cards disagree")
	}

	local := catalog[acp.AgentOpenCode]
	local.ModelProvider, local.Model = provider.ProviderOllama, "qwen3:8b"
	catalog[acp.AgentOpenCode] = local
	if v := view(t, svc, acp.AgentOpenCode); v.PaidAPI || v.Mode != ModeLocal {
		t.Errorf("opencode on ollama: paid=%v mode=%s", v.PaidAPI, v.Mode)
	}
}

// Kimi names both a subscription agent and a paid API; each has its own switch.
func TestAgentAndProviderWithOneNameKeepSeparateSwitches(t *testing.T) {
	svc := NewService(t.TempDir(), fakeACPInspector{}, nil, staticProviderSource{}, &memSettingStore{})
	agent := acp.LaunchIdentity{Agent: acp.AgentKimi, AuthKind: acp.AuthKindAPIKey}
	billed := acp.LaunchIdentity{Agent: acp.AgentOpenCode, ModelProvider: provider.ProviderKimi}

	if _, err := svc.SetPolicy(ProviderPolicy{ID: acp.AgentKimi, Enabled: true, PaidAPIEnabled: true}); err != nil {
		t.Fatal(err)
	}
	if svc.AllowLaunch(agent) != nil || svc.AllowLaunch(billed) == nil {
		t.Fatal("the agent's switch must allow the agent alone")
	}
	if _, err := svc.SetPolicy(ProviderPolicy{ID: acp.AgentKimi, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetPolicy(ProviderPolicy{ID: policyID(provider.ProviderKimi), PaidAPIEnabled: true}); err != nil {
		t.Fatal(err)
	}
	if svc.AllowLaunch(agent) == nil || svc.AllowLaunch(billed) != nil {
		t.Fatal("the paid API's switch must allow the paid API alone")
	}

	views, err := svc.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, view := range views {
		if seen[view.ID] {
			t.Errorf("two cards share the ID %q", view.ID)
		}
		seen[view.ID] = true
	}
}
