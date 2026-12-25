package mcp

import (
	"errors"

	"github.com/gluonfield/jaz/backend/internal/mcpconfig"
	"github.com/gluonfield/jaz/backend/internal/privacy"
)

// SetPrivacy makes remote MCP connects and OAuth sign-ins pass the Private
// Mode policy.
func (m *Manager) SetPrivacy(p *privacy.Service) { m.privacy.Store(p) }

// checkPrivacy gates every non-in-process server. With no policy wired it
// allows everything.
func (m *Manager) checkPrivacy(server mcpconfig.Server) error {
	p := m.privacy.Load()
	if p == nil {
		return nil
	}
	d := p.CheckMCPConnect(privacy.MCPTarget{Name: server.Name, Transport: server.Transport, URL: server.URL, Command: server.Command})
	if !d.Allowed {
		return errors.New("private mode: " + d.Reason)
	}
	if d.Warning != "" && m.log != nil {
		m.log.Printf("mcp %s: %s", server.Name, d.Warning)
	}
	return nil
}
