package acp

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/acpcredentials"
)

type denyLaunch struct{ seen LaunchIdentity }

func (d *denyLaunch) AllowLaunch(id LaunchIdentity) error {
	d.seen = id
	return errors.New("paid API is off")
}

func TestLaunchPolicyStopsAnAgentBeforeItsProcessStarts(t *testing.T) {
	policy := &denyLaunch{}
	m := NewManager(nil, Config{Root: t.TempDir()}, nil)
	m.SetLaunchPolicy(policy)
	env := map[string]string{"JAZ_ACP_CLAUDE_API_KEY": "test-key", "HOME": t.TempDir()}
	_, _, err := m.openConn(context.Background(), AgentClaude, AgentConfig{Command: "/does/not/exist"}, env, "", "", nil)
	if err == nil || err.Error() != "paid API is off" {
		t.Fatalf("err = %v", err)
	}
	if policy.seen.Agent != AgentClaude || policy.seen.AuthKind != AuthKindAPIKey {
		t.Fatalf("identity = %+v", policy.seen)
	}
}

// A cloud profile replaces the machine's own login, so it alone says who pays.
func TestLaunchPolicyReadsTheCloudProfile(t *testing.T) {
	key := acpcredentials.Profile{ID: "acp:claude", Agent: AgentClaude, Kind: acpcredentials.APIKey, APIKey: "test-key"}
	oauth := acpcredentials.Profile{ID: "acp:claude", Agent: AgentClaude, Kind: acpcredentials.OAuthBundle, OAuth: &acpcredentials.OAuthTokens{AccessToken: "t"}}
	for _, tc := range []struct {
		profile acpcredentials.Profile
		env     map[string]string
		apiKey  bool
	}{
		{profile: key, apiKey: true},
		{profile: oauth, env: map[string]string{"JAZ_ACP_CLAUDE_API_KEY": "test-key"}},
	} {
		policy := &denyLaunch{}
		m := NewManager(nil, Config{Root: t.TempDir()}, nil)
		m.SetLaunchPolicy(policy)
		env := map[string]string{"HOME": t.TempDir()}
		maps.Copy(env, tc.env)
		if _, _, err := m.openConn(context.Background(), AgentClaude, AgentConfig{Command: "/does/not/exist"}, env, "", "", &cloudLaunchAuth{initial: tc.profile}); err == nil {
			t.Fatal("the launch was not refused")
		}
		if got := policy.seen.AuthKind == AuthKindAPIKey; got != tc.apiKey {
			t.Fatalf("%s: identity = %+v", tc.profile.Kind, policy.seen)
		}
	}
}

// Who would be billed, for every agent: an API key or a per-use gateway must
// read as api_key, a subscription as not, and a model provider must be named.
func TestLaunchIdentityNamesWhoIsBilled(t *testing.T) {
	codexDir := func(auth string) string {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(auth), 0o600); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	existing := func(dir string) AgentAuthConfig { return AgentAuthConfig{Mode: AuthModeExistingCLI, Path: dir} }
	codex := func(provider string, auth AgentAuthConfig) AgentConfig {
		return AgentConfig{ProviderMode: AgentProviderModeAgentDefaults, ModelProvider: provider, Model: "m", Auth: auth}
	}
	subscription := codexDir(`{"auth_mode":"chatgpt","tokens":{"access_token":"a","refresh_token":"r"}}`)
	keyLogin := codexDir(`{"auth_mode":"apikey","OPENAI_API_KEY":"test-key"}`)
	builtin := BuiltinAgents()
	claudeCLI := func(env map[string]string) AgentConfig {
		return AgentConfig{Auth: existing(t.TempDir()), Env: env}
	}
	for _, tc := range []struct {
		name, agent string
		cfg         AgentConfig
		env         map[string]string
		apiKey      bool
		provider    string
		local       bool
	}{
		{name: "codex subscription", agent: AgentCodex, cfg: codex("openai", existing(subscription))},
		{name: "codex api key login", agent: AgentCodex, cfg: codex("openai", existing(keyLogin)), apiKey: true},
		{name: "codex app key", agent: AgentCodex, cfg: codex("openai", AgentAuthConfig{}), env: map[string]string{"JAZ_ACP_CODEX_API_KEY": "k"}, apiKey: true},
		{name: "codex openai api", agent: AgentCodex, cfg: codex(CodexProviderOpenAIAPIKey, AgentAuthConfig{}), provider: "openai"},
		{name: "codex openrouter", agent: AgentCodex, cfg: codex("openrouter", AgentAuthConfig{}), provider: "openrouter"},
		{name: "codex ollama", agent: AgentCodex, cfg: codex("ollama", AgentAuthConfig{}), provider: "ollama", local: true},
		{name: "claude bearer token", agent: AgentClaude, cfg: claudeCLI(map[string]string{"ANTHROPIC_AUTH_TOKEN": "t"}), apiKey: true},
		{name: "claude bedrock", agent: AgentClaude, cfg: claudeCLI(map[string]string{"CLAUDE_CODE_USE_BEDROCK": "1"}), apiKey: true},
		{name: "claude vertex", agent: AgentClaude, cfg: claudeCLI(map[string]string{"CLAUDE_CODE_USE_VERTEX": "1"}), apiKey: true},
		{name: "claude foundry", agent: AgentClaude, cfg: claudeCLI(map[string]string{"CLAUDE_CODE_USE_FOUNDRY": "1"}), apiKey: true},
		{name: "claude subscription token", agent: AgentClaude, cfg: claudeCLI(map[string]string{"CLAUDE_CODE_OAUTH_TOKEN": "t"})},
		{name: "claude plain ambient key is stripped", agent: AgentClaude, cfg: claudeCLI(map[string]string{"ANTHROPIC_API_KEY": "k"})},
		{name: "claude app key", agent: AgentClaude, cfg: AgentConfig{}, env: map[string]string{"JAZ_ACP_CLAUDE_API_KEY": "k"}, apiKey: true},
		{name: "kimi", agent: AgentKimi},
		{name: "grok", agent: AgentGrok},
		{name: "grok app key", agent: AgentGrok, env: map[string]string{"JAZ_ACP_GROK_API_KEY": "k"}, apiKey: true},
		{name: "opencode default", agent: AgentOpenCode, cfg: builtin[AgentOpenCode], provider: "openrouter"},
		{name: "opencode ollama", agent: AgentOpenCode, cfg: AgentConfig{ProviderMode: AgentProviderModeAgentDefaults, ModelProvider: "ollama", Model: "qwen3:8b"}, provider: "ollama", local: true},
		{name: "antigravity", agent: AgentAntigravity},
		{name: "muse", agent: AgentMuse},
		{name: "copilot", agent: AgentCopilot},
		{name: "microsoft copilot", agent: AgentMicrosoftCopilot},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("HOME", t.TempDir())
			t.Setenv("PATH", t.TempDir())
			m := NewManager(nil, Config{Root: root, Env: tc.env}, nil)
			got := m.launchIdentity(tc.agent, tc.cfg, m.processEnv(tc.agent, tc.cfg))
			if (got.AuthKind == AuthKindAPIKey) != tc.apiKey && tc.provider == "" || got.ModelProvider != tc.provider || got.Local != tc.local {
				t.Fatalf("identity = %+v, want apiKey=%v provider=%q local=%v", got, tc.apiKey, tc.provider, tc.local)
			}
		})
	}
}
