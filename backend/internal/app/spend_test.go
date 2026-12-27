package app

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/provider"
	"github.com/gluonfield/jaz/backend/internal/providershub"
	"github.com/gluonfield/jaz/backend/internal/runtimefiles"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
	"github.com/gluonfield/jaz/backend/internal/voice/live"
	"github.com/gluonfield/jaz/backend/internal/voice/mistral"
)

func TestServerWiringStopsAPaidAgentLaunch(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("JAZ_ACP_CLAUDE_API_KEY", "test-key")
	root := t.TempDir()
	store, err := sqlitestore.New(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	manager := acp.NewManager(store, acp.Config{Root: root, Agents: map[string]acp.AgentConfig{
		acp.AgentClaude: {Command: "/does/not/exist"},
	}}, nil)
	di := &DIModuleServices{ProvidersHub: providershub.NewService(root, manager, nil, nil, store)}
	ConfigurePrivacy(manager, nil, nil, di, nil, nil)

	_, err = manager.Spawn(context.Background(), acp.SpawnRequest{ACPAgent: acp.AgentClaude, Slug: "paid"})
	if err == nil || !strings.Contains(err.Error(), "paid API is off") {
		t.Fatalf("spawn with an API key while the switch is off: %v", err)
	}
}

func TestOpenAIVoiceKeyNeedsThePaidSwitch(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	store, err := sqlitestore.New(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	source := fakeKeys{provider.ProviderOpenAI: {APIKey: "fake-key"}}
	credentials := NewVoiceCredentials(store, acp.BuiltinAgents(), source, runtimefiles.New(root), nil)

	if got, err := credentials(live.ProviderAPI); err == nil || got.Token != "" {
		t.Fatalf("live voice got a paid key while off: %+v, %v", got, err)
	}
	hub := providershub.NewService(root, nil, nil, source, store)
	if _, err := hub.SetPolicy(providershub.ProviderPolicy{ID: provider.ProviderOpenAI, PaidAPIEnabled: true}); err != nil {
		t.Fatal(err)
	}
	if got, err := credentials(live.ProviderAPI); err != nil || got.Token != "fake-key" {
		t.Fatalf("after the user turned it on: %+v, %v", got, err)
	}
}

func TestMistralVoiceNeedsThePaidSwitch(t *testing.T) {
	root := t.TempDir()
	store, err := sqlitestore.New(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	hub := providershub.NewService(root, nil, nil, nil, store)
	client := mistral.New(mistral.Config{APIKey: "fake", BaseURL: "https://voice.invalid/v1"})
	ConfigurePrivacy(acp.NewManager(store, acp.Config{Root: root}, nil), nil, nil, &DIModuleServices{ProvidersHub: hub}, client, client)

	if _, err := client.Speak(context.Background(), "hello"); err == nil || !strings.Contains(err.Error(), "paid API is off") {
		t.Fatalf("speech while off: %v", err)
	}
	views, err := hub.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(views, func(v providershub.ProviderView) bool { return v.ID == "mistral" && v.PaidAPI && !v.PaidAPIEnabled }) {
		t.Fatal("no card for the user to turn Mistral voice on")
	}
}

type fakeKeys map[string]provider.ModelProviderConfig

func (f fakeKeys) Providers() map[string]provider.ModelProviderConfig { return f }
func (fakeKeys) Reload() error                                        { return nil }
