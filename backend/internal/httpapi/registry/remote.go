package registry

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gluonfield/jaz/backend/internal/httpapi"
	"github.com/gluonfield/jaz/backend/internal/mcpconfig"
	"github.com/gluonfield/jaz/backend/internal/registry"
)

// MCPServerLister returns the MCP servers installed in the app.
type MCPServerLister interface {
	ListMCPServers() ([]mcpconfig.Server, error)
}

// RemoteServers searches the official MCP Registry.
func (h Handler) RemoteServers(w http.ResponseWriter, r *http.Request) {
	if h.Remote == nil {
		httpapi.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "registry_unavailable"})
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	page, err := h.Remote.Search(r.Context(), q.Get("search"), q.Get("cursor"), limit)
	if err != nil {
		code := "registry_unavailable"
		if errors.Is(err, registry.ErrRemoteSchema) {
			code = "registry_schema_mismatch"
		}
		httpapi.WriteJSON(w, http.StatusBadGateway, map[string]string{"error": code, "detail": err.Error()})
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, page)
}

// MCPHealth connects to one installed MCP server, lists its tools and reports.
func (h Handler) MCPHealth(w http.ResponseWriter, r *http.Request) {
	if h.MCPServers == nil {
		httpapi.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "mcp_store_unavailable"})
		return
	}
	servers, err := h.MCPServers.ListMCPServers()
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, err)
		return
	}
	id := r.PathValue("id")
	for _, s := range servers {
		if s.ID == id {
			rep := registry.CheckHealth(r.Context(), s, 0, registry.HealthOptions{Installed: true})
			httpapi.WriteJSON(w, http.StatusOK, map[string]any{
				"ok": rep.OK, "latency_ms": rep.Latency.Milliseconds(), "tool_count": rep.ToolCount,
				"tool_names": rep.ToolNames, "error_class": rep.ErrorClass, "error": rep.Error,
			})
			return
		}
	}
	httpapi.WriteJSON(w, http.StatusNotFound, map[string]string{"error": "mcp_server_not_found"})
}
