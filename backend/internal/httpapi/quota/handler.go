package quota

import (
	"encoding/json"
	"net/http"

	"github.com/gluonfield/jaz/backend/internal/httpapi"
	"github.com/gluonfield/jaz/backend/internal/quota"
)

type Handler struct {
	Service *quota.Service
}

func (h Handler) Snapshot(w http.ResponseWriter, r *http.Request) {
	force, err := httpapi.QueryBool(r, "refresh")
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	snap := h.Service.Snapshot(r.Context(), force)
	httpapi.WriteJSON(w, http.StatusOK, snap)
}

func (h Handler) UpdateThresholds(w http.ResponseWriter, r *http.Request) {
	var body quota.ThresholdConfig
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	saved, err := h.Service.SaveThresholds(body)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, saved)
}
