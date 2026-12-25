// Package privacy exposes the Private Mode policy over HTTP. Routes are
// registered by the integrator; this package only provides handlers.
package privacy

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strconv"

	"github.com/gluonfield/jaz/backend/internal/httpapi"
	"github.com/gluonfield/jaz/backend/internal/privacy"
)

type Handler struct {
	Service *privacy.Service
}

// ready answers 503 when the service is missing.
func (h Handler) ready(w http.ResponseWriter) bool {
	if h.Service == nil {
		httpapi.WriteError(w, http.StatusServiceUnavailable, errors.New("private mode service unavailable"))
		return false
	}
	return true
}

// decodeJSON requires a JSON content type, rejects unknown fields and
// trailing data, and caps the body at 64 KiB. It writes the error response.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		httpapi.WriteError(w, http.StatusUnsupportedMediaType, errors.New("Content-Type must be application/json"))
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return false
	}
	if dec.More() {
		httpapi.WriteError(w, http.StatusBadRequest, errors.New("unexpected trailing data"))
		return false
	}
	return true
}

type policyResponse struct {
	privacy.Policy
	Limitation string `json:"limitation"`
}

// GetPolicy handles GET /v1/di/privacy.
func (h Handler) GetPolicy(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, policyResponse{h.Service.Policy(), privacy.LimitationText})
}

// SetPolicy handles PUT /v1/di/privacy with {"enabled": bool}.
func (h Handler) SetPolicy(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.Enabled == nil {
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
	if !h.ready(w) {
		return
	}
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
	if !h.ready(w) {
		return
	}
	var req checkRequest
	if !decodeJSON(w, r, &req) {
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
