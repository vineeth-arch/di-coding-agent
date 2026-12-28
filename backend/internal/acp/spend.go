package acp

import (
	"fmt"
	"strings"

	modelprovider "github.com/gluonfield/jaz/backend/internal/provider"
)

// LaunchIdentity is who would be billed for an agent process.
type LaunchIdentity struct {
	Agent         string
	ModelProvider string
	AuthKind      string
	Local         bool
}

// LaunchPolicy decides whether an agent process may start and spend money.
type LaunchPolicy interface {
	AllowLaunch(LaunchIdentity) error
}

// SetLaunchPolicy makes every agent process launch pass the paid API policy.
func (m *Manager) SetLaunchPolicy(p LaunchPolicy) {
	m.mu.Lock()
	m.launchPolicy = p
	m.mu.Unlock()
}

// checkSpend runs in openConn, the single point every agent launch goes
// through. With no policy wired (tests, embedded use) it allows everything.
func (m *Manager) checkSpend(name string, cfg AgentConfig, env map[string]string, cwd string, auth *cloudLaunchAuth) error {
	m.mu.RLock()
	p := m.launchPolicy
	m.mu.RUnlock()
	if p == nil {
		return nil
	}
	id := m.launchIdentity(name, cfg, env)
	if auth != nil {
		// The launch replaces the machine's own login with the cloud profile's.
		id.AuthKind = AuthKindOAuth
		if auth.initial.APIKey != "" {
			id.AuthKind = AuthKindAPIKey
		}
	}
	why := ""
	if id.Agent == AgentClaude {
		if why = claudeSettingsBilling(env, cwd); why != "" {
			id.AuthKind = AuthKindAPIKey
		}
	}
	err := p.AllowLaunch(id)
	if err != nil && why != "" {
		return fmt.Errorf("%w (%s)", err, why)
	}
	return err
}

func (m *Manager) launchIdentity(name string, cfg AgentConfig, env map[string]string) LaunchIdentity {
	name = CanonicalAgentName(name)
	providers := m.providers()
	auth := resolveAgentAuthWithProviders(name, cfg, m.cfg.Root, env, providers)
	id := LaunchIdentity{Agent: name, ModelProvider: BilledModelProvider(name, cfg), AuthKind: auth.Kind}
	// The launch env drops the app's source key once it is bound, so the bound
	// target is what tells that the process will bill a key.
	if spec, ok := resolveAgentAPIKeySpec(name); ok && env[spec.TargetEnv] != "" {
		id.AuthKind = AuthKindAPIKey
	}
	if name == AgentCodex && auth.Kind != AuthKindOAuth && CodexAPIKeyLogin(auth.Config.Path) {
		id.AuthKind = AuthKindAPIKey
	}
	if id.ModelProvider != "" {
		id.Local = modelprovider.IsLocalProvider(id.ModelProvider, modelprovider.ResolveModelProvider(id.ModelProvider, providers).Meta.BaseURL)
	}
	return id
}

// BilledModelProvider is the model provider an agent launch is billed by, or ""
// when the agent's own login decides.
func BilledModelProvider(agent string, cfg AgentConfig) string {
	switch CanonicalAgentName(agent) {
	case AgentOpenCode:
		return openCodeProviderID(cfg)
	case AgentCodex:
		if codexNativeOpenAIProvider(cfg.ModelProvider) {
			return ""
		}
		return codexProviderKeyID(cfg.ModelProvider)
	default:
		return strings.ToLower(strings.TrimSpace(cfg.ModelProvider))
	}
}
