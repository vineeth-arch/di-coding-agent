package providershub

import (
	"encoding/json"
	"errors"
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
	for _, id := range []string{"openrouter", "openai", "deepseek", "relay"} {
		paid[id] = viaProvider(id)
	}
	for id, launch := range paid {
		store := &memSettingStore{}
		svc := newService(store)
		err := svc.AllowLaunch(launch)
		if err == nil || !strings.Contains(err.Error(), "Studio > Providers") || !strings.Contains(err.Error(), "("+id+")") {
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
