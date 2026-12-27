package failover

import (
	"context"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/providershub"
)

// localRuntime maps local model providers to OpenCode, as the app does.
type localRuntime struct{ fakeRuntime }

func (localRuntime) AgentFor(id string) (string, bool) {
	if id == "ollama" || id == "lmstudio" {
		return "opencode", true
	}
	return id, true
}

func TestCodexLimitHandsOffToAnInstalledOllamaModel(t *testing.T) {
	runtime := &localRuntime{}
	service := NewService(&memSettings{}, fakeDirectory{views: []providershub.ProviderView{
		{ID: "ollama", Enabled: true, Health: providershub.HealthReady, Mode: providershub.ModeLocal, Models: []providershub.ModelDescriptor{
			{ID: "nomic-embed"}, {ID: "qwen3:8b", SupportsTools: true},
		}},
	}}, nil, runtime)
	result, err := service.ExecuteHandoff(context.Background(), HandoffRequest{
		SessionID: "s", TriggerError: "usage_limit_reached",
		Checkpoint: TaskCheckpoint{SessionID: "s", CurrentProvider: "codex"},
	})
	if err != nil || !result.OK {
		t.Fatalf("%+v %v", result, err)
	}
	want := ModelChoice{Agent: "ollama", ModelProvider: "ollama", Model: "qwen3:8b"}
	if len(runtime.choices) != 1 || runtime.choices[0] != want || result.SelectedModel != "qwen3:8b" {
		t.Fatalf("choice = %+v, want %+v", runtime.choices, want)
	}
}
