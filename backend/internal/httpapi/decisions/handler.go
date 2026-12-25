// Package decisions serves the user's side of project decisions: listing them
// and approving them. Agents can only propose (via MCP); approval is user-only.
package decisions

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gluonfield/jaz/backend/internal/httpapi"
	"github.com/gluonfield/jaz/backend/internal/memoryservice"
)

type Handler struct {
	Store *memoryservice.DecisionStore
}

func (h Handler) List(w http.ResponseWriter, r *http.Request) {
	if h.Store == nil {
		httpapi.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "decisions_unavailable"})
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := h.Store.List(r.Context(), r.PathValue("id"), r.URL.Query().Get("status"), limit)
	if err != nil {
		writeErr(w, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"decisions": items})
}

func (h Handler) Approve(w http.ResponseWriter, r *http.Request) {
	if h.Store == nil {
		httpapi.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "decisions_unavailable"})
		return
	}
	d, err := h.Store.Approve(r.Context(), r.PathValue("id"), r.PathValue("decisionID"), "user")
	if err != nil {
		writeErr(w, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, d)
}

func writeErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, memoryservice.ErrDecisionNotFound):
		httpapi.WriteError(w, http.StatusNotFound, err)
	case errors.Is(err, memoryservice.ErrDecisionSuperseded), errors.Is(err, memoryservice.ErrDecisionApproved):
		httpapi.WriteError(w, http.StatusConflict, err)
	case errors.Is(err, memoryservice.ErrInvalidDecision):
		httpapi.WriteError(w, http.StatusBadRequest, err)
	default:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	}
}
