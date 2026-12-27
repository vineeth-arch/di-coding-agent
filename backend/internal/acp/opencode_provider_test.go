package acp

import (
	"strings"
	"testing"
)

func TestOpenCodeWithoutAProviderNeverFallsBackToOpenRouter(t *testing.T) {
	manager := NewManager(nil, Config{Root: t.TempDir()}, nil)
	for _, model := range []string{"", "some-model"} {
		env, err := manager.openCodeTestEnv(t, AgentConfig{ProviderMode: AgentProviderModeAgentDefaults, Model: model})
		if err == nil || !strings.Contains(err.Error(), "model provider") {
			t.Errorf("model %q launched: %v %q", model, err, env["OPENCODE_CONFIG_CONTENT"])
		}
	}
	env, err := manager.openCodeTestEnv(t, AgentConfig{ProviderMode: AgentProviderModeAgentDefaults, ModelProvider: "openrouter"})
	if err != nil || env["OPENCODE_CONFIG_CONTENT"] == "" {
		t.Fatalf("an explicit OpenRouter choice: %v", err)
	}
}
