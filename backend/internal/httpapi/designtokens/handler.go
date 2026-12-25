// Package designtokens serves the design-token editor and click-to-source
// inspector for a project's own web folder. Routes are registered by the
// integrator; see HANDOFF-track-j.md.
package designtokens

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"time"

	dt "github.com/gluonfield/jaz/backend/internal/designtokens"
	"github.com/gluonfield/jaz/backend/internal/httpapi"
	"github.com/gluonfield/jaz/backend/internal/inspect"
	"github.com/gluonfield/jaz/backend/internal/projects"
)

const (
	maxBody        = 64 << 10
	requestTimeout = 15 * time.Second
)

// ProjectFolders resolves a project's start folder.
type ProjectFolders interface {
	StartFolder(ctx context.Context, id string) (*projects.StartFolder, error)
}

type Handler struct {
	Folders ProjectFolders
}

type updateRequest struct {
	File     string `json:"file"`
	Name     string `json:"name"`
	Selector string `json:"selector"`
	OldValue string `json:"oldValue"`
	NewValue string `json:"newValue"`
}

// dir returns the project folder, or writes the error response.
func (h *Handler) dir(w http.ResponseWriter, r *http.Request) (string, bool) {
	if h == nil || h.Folders == nil {
		httpapi.WriteError(w, http.StatusServiceUnavailable, errors.New("design tools unavailable"))
		return "", false
	}
	id := r.PathValue("id")
	if id == "" {
		httpapi.WriteError(w, http.StatusBadRequest, errors.New("project id required"))
		return "", false
	}
	folder, err := h.Folders.StartFolder(r.Context(), id)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, err)
		return "", false
	}
	if folder == nil || folder.Path == "" {
		httpapi.WriteError(w, http.StatusNotFound, errors.New("project has no folder"))
		return "", false
	}
	return folder.Path, true
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, errors.New("invalid JSON body"))
		return false
	}
	return true
}

// GetTokens handles GET /v1/di/projects/{id}/design/tokens.
func (h *Handler) GetTokens(w http.ResponseWriter, r *http.Request) {
	dir, ok := h.dir(w, r)
	if !ok {
		return
	}
	tokens, err := dt.Scan(dir)
	if err != nil {
		httpapi.WriteError(w, statusFor(err), err)
		return
	}
	if tokens == nil {
		tokens = []dt.Token{}
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"tokens": tokens})
}

// PutToken handles PUT /v1/di/projects/{id}/design/tokens.
func (h *Handler) PutToken(w http.ResponseWriter, r *http.Request) {
	dir, ok := h.dir(w, r)
	if !ok {
		return
	}
	var req updateRequest
	if !decode(w, r, &req) {
		return
	}
	diff, err := dt.Update(dir, req.File, req.Name, req.Selector, req.OldValue, req.NewValue)
	if err != nil {
		httpapi.WriteError(w, statusFor(err), err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"diff": diff})
}

// Inspect handles POST /v1/di/projects/{id}/design/inspect.
func (h *Handler) Inspect(w http.ResponseWriter, r *http.Request) {
	dir, ok := h.dir(w, r)
	if !ok {
		return
	}
	var el inspect.Element
	if !decode(w, r, &el) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	res, err := inspect.Locate(ctx, dir, el)
	if err != nil {
		httpapi.WriteError(w, statusFor(err), err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, res)
}

func statusFor(err error) int {
	switch {
	case errors.Is(err, dt.ErrConflict):
		return http.StatusConflict
	case errors.Is(err, dt.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, dt.ErrInvalid), errors.Is(err, dt.ErrOutsideRoot),
		errors.Is(err, inspect.ErrInvalid), errors.Is(err, inspect.ErrOutsideRoot),
		errors.Is(err, fs.ErrNotExist):
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}
