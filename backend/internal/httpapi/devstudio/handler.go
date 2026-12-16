package devstudio

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gluonfield/jaz/backend/internal/devstudio"
	"github.com/gluonfield/jaz/backend/internal/httpapi"
)

type Handler struct {
	Service   *devstudio.Service
	StopAllFn func() int
}

func (h Handler) Overview(w http.ResponseWriter, r *http.Request) {
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{
		"proposals":    h.Service.ListProposals(),
		"roles":        h.Service.RolePresets(),
		"integrations": h.Service.DiscoverDevIntegrations(),
		"audit_log":    h.Service.AuditLog(),
	})
}

func (h Handler) Propose(w http.ResponseWriter, r *http.Request) {
	var body devstudio.ImproveRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	prop, err := h.Service.ProposeImprovement(r.Context(), body)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, prop)
}

func (h Handler) Approve(w http.ResponseWriter, r *http.Request) {
	prop, err := h.Service.ApproveProposal(r.Context(), r.PathValue("id"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, prop)
}

func (h Handler) Rollback(w http.ResponseWriter, r *http.Request) {
	prop, err := h.Service.RollbackProposal(r.Context(), r.PathValue("id"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, prop)
}

func (h Handler) StopAllAgents(w http.ResponseWriter, r *http.Request) {
	stopped := 0
	if h.StopAllFn != nil {
		stopped = h.StopAllFn()
	}
	h.Service.RecordAudit("user", "stop_all_agents", "all", "stopped")
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "stopped": stopped})
}

var errNotImplemented = errors.New("not implemented yet")

// Collect captures the diff and test results of a finished proposal run. Lane C.
func (h Handler) Collect(w http.ResponseWriter, r *http.Request) {
	httpapi.WriteError(w, http.StatusNotImplemented, errNotImplemented)
}

// Activate merges an approved, tested proposal. Lane C.
func (h Handler) Activate(w http.ResponseWriter, r *http.Request) {
	httpapi.WriteError(w, http.StatusNotImplemented, errNotImplemented)
}

// SetRepo sets the Design Insaeit Agent source folder. Lane C.
func (h Handler) SetRepo(w http.ResponseWriter, r *http.Request) {
	httpapi.WriteError(w, http.StatusNotImplemented, errNotImplemented)
}
