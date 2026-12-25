// Package privacy exposes the Private Mode policy over HTTP. Routes are
// registered by the integrator; this package only provides handlers.
package privacy

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/gluonfield/jaz/backend/internal/httpapi"
	"github.com/gluonfield/jaz/backend/internal/privacy"
)

type Handler struct {
	Service *privacy.Service
}

type policyResponse struct {
	privacy.Policy
	Limitation string `json:"limitation"`
}

// GetPolicy handles GET /v1/di/privacy.
func (h Handler) GetPolicy(w http.ResponseWriter, r *http.Request) {
	httpapi.WriteJSON(w, http.StatusOK, policyResponse{h.Service.Policy(), privacy.LimitationText})
}

// SetPolicy handles PUT /v1/di/privacy with {"enabled": bool}.
func (h Handler) SetPolicy(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil || body.Enabled == nil {
		httpapi.WriteError(w, http.StatusBadRequest, errors.New("body must be {\"enabled\": true|false}"))
		return
	}
	p, err := h.Service.SetEnabled(*body.Enabled)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, policyResponse{p, privacy.LimitationText})
}

// Audit handles GET /v1/di/privacy/audit?limit=N (default 100, max 1000).
func (h Handler) Audit(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			httpapi.WriteError(w, http.StatusBadRequest, errors.New("limit must be a positive integer"))
			return
		}
		limit = n
	}
	entries, err := h.Service.RecentAudit(limit)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, err)
		return
	}
	if entries == nil {
		entries = []privacy.AuditEntry{}
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

type checkRequest struct {
	Kind  string                `json:"kind"`
	Agent *privacy.LaunchTarget `json:"agent,omitempty"`
	MCP   *privacy.MCPTarget    `json:"mcp,omitempty"`
}

// Check handles POST /v1/di/privacy/check. It previews a decision without
// writing to the audit log.
func (h Handler) Check(w http.ResponseWriter, r *http.Request) {
	var req checkRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	switch {
	case req.Kind == "agent" && req.Agent != nil:
		httpapi.WriteJSON(w, http.StatusOK, h.Service.PreviewAgentLaunch(*req.Agent))
	case req.Kind == "mcp" && req.MCP != nil:
		httpapi.WriteJSON(w, http.StatusOK, h.Service.PreviewMCPConnect(*req.MCP))
	default:
		httpapi.WriteError(w, http.StatusBadRequest, errors.New(`kind must be "agent" with an "agent" object, or "mcp" with an "mcp" object`))
	}
}
