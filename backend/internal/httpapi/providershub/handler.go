package providershub

import (
	"encoding/json"
	"net/http"

	"github.com/gluonfield/jaz/backend/internal/httpapi"
	"github.com/gluonfield/jaz/backend/internal/providershub"
)

type Handler struct {
	Service *providershub.Service
}

func (h Handler) List(w http.ResponseWriter, r *http.Request) {
	views, err := h.Service.List(r.Context())
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"providers": views})
}

func (h Handler) TestConnection(w http.ResponseWriter, r *http.Request) {
	res, err := h.Service.TestConnection(r.Context(), r.PathValue("id"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, res)
}

func (h Handler) SetPolicy(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled        bool `json:"enabled"`
		PaidAPIEnabled bool `json:"paid_api_enabled"`
		PreferredOrder int  `json:"preferred_order"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	saved, err := h.Service.SetPolicy(providershub.ProviderPolicy{
		ID:             r.PathValue("id"),
		Enabled:        body.Enabled,
		PaidAPIEnabled: body.PaidAPIEnabled,
		PreferredOrder: body.PreferredOrder,
	})
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, saved)
}
