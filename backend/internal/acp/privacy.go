package acp

import (
	"errors"
	"strings"

	"github.com/gluonfield/jaz/backend/internal/privacy"
)

// SetPrivacy makes every agent process launch pass the Private Mode policy.
func (m *Manager) SetPrivacy(p *privacy.Service) {
	m.mu.Lock()
	m.privacy = p
	m.mu.Unlock()
}

// checkPrivacy runs in openConn, the single point every agent launch goes
// through. With no policy wired (tests, embedded use) it allows everything.
func (m *Manager) checkPrivacy(name string, cfg AgentConfig) error {
	m.mu.Lock()
	p := m.privacy
	m.mu.Unlock()
	if p == nil {
		return nil
	}
	target := privacy.LaunchTarget{Agent: name, Provider: cfg.ModelProvider, Model: cfg.Model}
	if u := strings.TrimSpace(cfg.URL); u != "" {
		target.BaseURL, target.BaseURLResolved = u, true
	} else if id := strings.TrimSpace(cfg.ModelProvider); id != "" {
		if pc, ok := m.providers()[id]; ok {
			target.BaseURL, target.BaseURLResolved = strings.TrimSpace(pc.BaseURL), true
		}
	}
	if d := p.CheckAgentLaunch(target); !d.Allowed {
		return errors.New("private mode: " + d.Reason)
	}
	return nil
}
