package failover

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gluonfield/jaz/backend/internal/diops"
	"github.com/gluonfield/jaz/backend/internal/failover"
	"github.com/gluonfield/jaz/backend/internal/httpapi"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

// SessionLoader reads thread metadata for the recovery views.
type SessionLoader interface {
	LoadSession(id string) (storage.Session, error)
}

type Handler struct {
	Service  *failover.Service
	Ops      diops.Ops
	Sessions SessionLoader
	Settings storage.SettingsStorage
}

var errNotImplemented = errors.New("not implemented yet")

// Reconcile records the user's answer for an uncertain tool operation.
// Lane B implements it.
func (h Handler) Reconcile(w http.ResponseWriter, r *http.Request) {
	httpapi.WriteError(w, http.StatusNotImplemented, errNotImplemented)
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
