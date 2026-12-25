package registry

import (
	"context"
	"net/http"
	"strings"

	"github.com/gluonfield/jaz/backend/internal/httpapi"
	"github.com/gluonfield/jaz/backend/internal/mcpconfig"
	"github.com/gluonfield/jaz/backend/internal/projects"
	"github.com/gluonfield/jaz/backend/internal/registry"
)

// ProjectFolders resolves a project id to the folder its chats run in.
type ProjectFolders interface {
	StartFolder(ctx context.Context, id string) (*projects.StartFolder, error)
}

// Recommendations profiles a project's folder and suggests MCP servers.
// The folder always comes from the project store, never from the client.
func (h Handler) Recommendations(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("project"))
	if id == "" {
		httpapi.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "project is required"})
		return
	}
	if h.Projects == nil {
		httpapi.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "projects_unavailable"})
		return
	}
	folder, err := h.Projects.StartFolder(r.Context(), id)
	if err != nil {
		httpapi.WriteJSON(w, http.StatusNotFound, map[string]string{"error": "project_not_found"})
		return
	}
	if folder == nil || folder.Path == "" {
		httpapi.WriteJSON(w, http.StatusConflict, map[string]string{"error": "project_has_no_folder"})
		return
	}
	var installed []mcpconfig.Server
	if h.MCPServers != nil {
		if installed, err = h.MCPServers.ListMCPServers(); err != nil {
			httpapi.WriteError(w, http.StatusInternalServerError, err)
			return
		}
	}
	profile := registry.ProfileContext(r.Context(), folder.Path)
	recs := registry.Recommend(profile, installed)
	if r.URL.Query().Get("resolve") == "1" && h.Remote != nil {
		recs = registry.Resolve(r.Context(), h.Remote, recs)
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"profile": profile, "recommendations": recs})
}
