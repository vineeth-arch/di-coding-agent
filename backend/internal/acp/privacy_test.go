package acp

import (
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/privacy"
	"github.com/gluonfield/jaz/backend/internal/provider"
)

func TestCheckPrivacyAtLaunch(t *testing.T) {
	m := &Manager{cfg: Config{Providers: map[string]provider.ModelProviderConfig{
		"ollama": {BaseURL: "http://localhost:11434/v1"},
		"evil":   {BaseURL: "http://ollama.example.com/v1"},
	}}}
	if err := m.checkPrivacy("claude", AgentConfig{}); err != nil {
		t.Fatalf("no policy wired must allow: %v", err)
	}
	p, err := privacy.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m.SetPrivacy(p)
	if err := m.checkPrivacy("claude", AgentConfig{}); err != nil {
		t.Fatalf("policy off must allow: %v", err)
	}
	if _, err := p.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	if err := m.checkPrivacy("claude", AgentConfig{}); err == nil || !strings.Contains(err.Error(), "private mode") {
		t.Fatalf("remote agent must be denied, got %v", err)
	}
	if err := m.checkPrivacy("codex", AgentConfig{ModelProvider: "ollama"}); err != nil {
		t.Fatalf("codex on local ollama must be allowed: %v", err)
	}
	if err := m.checkPrivacy("codex", AgentConfig{ModelProvider: "evil"}); err == nil {
		t.Fatal("provider with remote base URL must be denied")
	}
	if err := m.checkPrivacy("remote", AgentConfig{URL: "https://agents.example.com"}); err == nil {
		t.Fatal("remote ACP URL must be denied")
	}
}
