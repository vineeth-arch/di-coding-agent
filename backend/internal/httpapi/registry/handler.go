package registry

import (
	"encoding/json"
	"net/http"

	"github.com/gluonfield/jaz/backend/internal/httpapi"
	"github.com/gluonfield/jaz/backend/internal/registry"
)

type Handler struct {
	Service    *registry.Service
	Remote     *registry.RemoteClient
	MCPServers MCPServerLister
	Projects   ProjectFolders
}

func (h Handler) Discover(w http.ResponseWriter, r *http.Request) {
	entries, err := h.Service.Discover()
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{
		"entries": entries,
		"backups": h.Service.Backups(),
	})
}

func (h Handler) Import(w http.ResponseWriter, r *http.Request) {
	var body registry.ImportRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	res, err := h.Service.Consolidate(body)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, res)
}

func (h Handler) Rollback(w http.ResponseWriter, r *http.Request) {
	if err := h.Service.Rollback(r.PathValue("id")); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h Handler) Toggle(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	if err := h.Service.Toggle(r.PathValue("id"), body.Enabled); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h Handler) ExportRulesync(w http.ResponseWriter, r *http.Request) {
	var body registry.ExportRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	res, err := h.Service.ExportRulesync(body)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, res)
}
