package failover

import (
	"encoding/json"
	"net/http"

	"github.com/gluonfield/jaz/backend/internal/httpapi"
	"github.com/gluonfield/jaz/backend/internal/failover"
)

type Handler struct {
	Service *failover.Service
}

func (h Handler) GetPolicy(w http.ResponseWriter, r *http.Request) {
	httpapi.WriteJSON(w, http.StatusOK, h.Service.Policy())
}

func (h Handler) SavePolicy(w http.ResponseWriter, r *http.Request) {
	var body failover.RoutingPolicy
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	saved, err := h.Service.SavePolicy(body)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, saved)
}

func (h Handler) Handoff(w http.ResponseWriter, r *http.Request) {
	var body failover.HandoffRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	res, err := h.Service.ExecuteHandoff(r.Context(), body)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, res)
}

func (h Handler) GetCheckpoint(w http.ResponseWriter, r *http.Request) {
	cp, err := h.Service.LoadCheckpoint(r.PathValue("session"))
	if err != nil {
		httpapi.WriteError(w, http.StatusNotFound, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, cp)
}

func (h Handler) ExportCheckpoint(w http.ResponseWriter, r *http.Request) {
	cp, err := h.Service.LoadCheckpoint(r.PathValue("session"))
	if err != nil {
		httpapi.WriteError(w, http.StatusNotFound, err)
		return
	}
	if r.URL.Query().Get("format") == "json" {
		httpapi.WriteJSON(w, http.StatusOK, cp)
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(h.Service.ExportHandoffMarkdown(cp)))
}

func (h Handler) ForkCheckpoint(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TargetSessionID string `json:"target_session_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	cp, err := h.Service.ForkCheckpoint(r.PathValue("session"), body.TargetSessionID)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, cp)
}
