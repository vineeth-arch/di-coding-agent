// Package prwatch serves the pull request watch of a thread. Routes are
// registered by the app package.
package prwatch

import (
	"context"
	"errors"
	"net/http"

	"github.com/gluonfield/jaz/backend/internal/github"
	"github.com/gluonfield/jaz/backend/internal/httpapi"
	"github.com/gluonfield/jaz/backend/internal/prwatch"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

type Service interface {
	View(sessionID string) (prwatch.View, error)
	Enable(ctx context.Context, sessionID string) (prwatch.View, error)
	Disable(sessionID string) (prwatch.View, error)
	Reset(sessionID string) (prwatch.View, error)
}

type Handler struct{ Service Service }

func (h Handler) Get(w http.ResponseWriter, r *http.Request) {
	view, err := h.Service.View(r.PathValue("session"))
	respond(w, view, err)
}

func (h Handler) Enable(w http.ResponseWriter, r *http.Request) {
	view, err := h.Service.Enable(r.Context(), r.PathValue("session"))
	respond(w, view, err)
}

func (h Handler) Disable(w http.ResponseWriter, r *http.Request) {
	view, err := h.Service.Disable(r.PathValue("session"))
	respond(w, view, err)
}

func (h Handler) Reset(w http.ResponseWriter, r *http.Request) {
	view, err := h.Service.Reset(r.PathValue("session"))
	respond(w, view, err)
}

func respond(w http.ResponseWriter, view prwatch.View, err error) {
	if err == nil {
		httpapi.WriteJSON(w, http.StatusOK, view)
		return
	}
	code := http.StatusBadGateway
	switch {
	case errors.Is(err, storage.ErrSessionNotFound):
		code = http.StatusNotFound
	case errors.Is(err, github.ErrNoPR), errors.Is(err, github.ErrNotInstalled), errors.Is(err, github.ErrNotLoggedIn),
		errors.Is(err, prwatch.ErrFinished), errors.Is(err, prwatch.ErrNoDirectory), errors.Is(err, prwatch.ErrNotWatching):
		code = http.StatusConflict
	}
	httpapi.WriteError(w, code, err)
}
