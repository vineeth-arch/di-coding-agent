package failover

import (
	"context"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/providershub"
)

func TestRoutingSwitchesChangeTheFallback(t *testing.T) {
	ready := func(id string, mode providershub.AuthMode, enabled bool) providershub.ProviderView {
		v := providershub.ProviderView{Enabled: enabled, Health: providershub.HealthReady}
		v.ID, v.Mode = id, mode
		return v
	}
	views := []providershub.ProviderView{
		ready("claude", providershub.ModeSubscription, true),
		ready("ollama", providershub.ModeLocal, true),
		ready("grok", providershub.ModeSubscription, true),
	}
	run := func(edit func(*RoutingPolicy, []providershub.ProviderView)) (HandoffResult, *fakeRuntime, error) {
		all := append([]providershub.ProviderView(nil), views...)
		policy := DefaultPolicy()
		policy.PreferredOrder = []string{"claude", "ollama", "grok"}
		edit(&policy, all)
		runtime := &fakeRuntime{}
		service := NewService(&memSettings{}, fakeDirectory{all}, nil, runtime)
		if _, err := service.SavePolicy(policy); err != nil {
			t.Fatal(err)
		}
		result, err := service.ExecuteHandoff(context.Background(), HandoffRequest{
			SessionID: "s", TriggerError: "weekly limit reached", TriggerStatus: 429,
			Checkpoint: TaskCheckpoint{SessionID: "s", CurrentProvider: "codex"},
		})
		return result, runtime, err
	}
	picks := func(name, want string, edit func(*RoutingPolicy, []providershub.ProviderView)) {
		result, _, err := run(edit)
		if err != nil || result.SelectedProvider != want {
			t.Errorf("%s: got %q %v, want %q", name, result.SelectedProvider, err, want)
		}
	}

	picks("saved order", "claude", func(*RoutingPolicy, []providershub.ProviderView) {})
	picks("reordered", "grok", func(p *RoutingPolicy, _ []providershub.ProviderView) { p.PreferredOrder = []string{"grok", "claude"} })
	picks("provider off", "ollama", func(_ *RoutingPolicy, v []providershub.ProviderView) { v[0].Enabled = false })
	picks("local only", "ollama", func(p *RoutingPolicy, _ []providershub.ProviderView) { p.Mode = ModeLocalOnly })

	result, runtime, err := run(func(p *RoutingPolicy, _ []providershub.ProviderView) { p.Mode = ModeSuggestFallback })
	if err != nil || !result.SuggestedOnly || len(runtime.switched) != 0 {
		t.Errorf("suggest: switched %v, %+v %v", runtime.switched, result.SuggestedOnly, err)
	}
	for name, edit := range map[string]func(*RoutingPolicy, []providershub.ProviderView){
		"manual": func(p *RoutingPolicy, _ []providershub.ProviderView) { p.Mode = ModeManual },
		"paused": func(p *RoutingPolicy, _ []providershub.ProviderView) { p.Stopped = true },
	} {
		result, runtime, _ := run(edit)
		if result.SelectedProvider != "" || len(runtime.switched) != 0 {
			t.Errorf("%s: switched to %q", name, result.SelectedProvider)
		}
	}
}
