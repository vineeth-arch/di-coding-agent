package acp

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
func (m *Manager) checkSpend(name string, cfg AgentConfig, env map[string]string) error {
	m.mu.RLock()
	p := m.launchPolicy
	m.mu.RUnlock()
	if p == nil {
		return nil
	}
	return p.AllowLaunch(m.launchIdentity(name, cfg, env))
}

func (m *Manager) launchIdentity(name string, cfg AgentConfig, env map[string]string) LaunchIdentity {
	auth := resolveAgentAuthWithProviders(name, cfg, m.cfg.Root, env, m.providers())
	return LaunchIdentity{Agent: CanonicalAgentName(name), ModelProvider: cfg.ModelProvider, AuthKind: auth.Kind}
}
