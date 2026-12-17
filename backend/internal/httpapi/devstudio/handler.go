package devstudio

import (
	"encoding/json"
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
		"activation_available": h.Service.ActivationAvailable(),
		"repo_dir":             h.Service.RepoDir(r.Context()),
		"proposals":            h.Service.ListProposals(),
		"roles":                h.Service.RolePresets(),
		"integrations":         h.Service.DiscoverDevIntegrations(),
		"audit_log":            h.Service.AuditLog(),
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

func (h Handler) Collect(w http.ResponseWriter, r *http.Request) {
	prop, err := h.Service.CollectProposal(r.Context(), r.PathValue("id"))
	if err != nil {
		httpapi.WriteError(w, http.StatusConflict, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, prop)
}

func (h Handler) Activate(w http.ResponseWriter, r *http.Request) {
	prop, err := h.Service.ActivateProposal(r.Context(), r.PathValue("id"))
	if err != nil {
		httpapi.WriteError(w, http.StatusConflict, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, prop)
}

func (h Handler) SetRepo(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RepoDir string `json:"repo_dir"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	dir, err := h.Service.SetRepo(r.Context(), body.RepoDir)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]string{"repo_dir": dir})
}
