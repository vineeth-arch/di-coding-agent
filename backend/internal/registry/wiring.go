package registry

import (
	"github.com/gluonfield/jaz/backend/internal/diops"
	"github.com/gluonfield/jaz/backend/internal/mcpconfig"
)

// MCPStore is the app's MCP server store that ACP agents and the MCP gateway
// read from. Registry imports and toggles must go through it to take effect.
type MCPStore interface {
	ListMCPServers() ([]mcpconfig.Server, error)
	CreateMCPServer(input mcpconfig.ServerInput) (mcpconfig.Server, error)
	UpdateMCPServer(id string, input mcpconfig.ServerInput) (mcpconfig.Server, error)
}

// SetRuntime connects the registry to the live MCP store and server ops so
// imports and toggles change what agents can actually use.
func (s *Service) SetRuntime(mcp MCPStore, ops *diops.Late) {
	s.mcp = mcp
	s.ops = ops
}
