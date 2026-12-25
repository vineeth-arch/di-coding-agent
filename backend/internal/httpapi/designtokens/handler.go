// Package designtokens serves the design-token editor and click-to-source
// inspector for a project's own web folder. Routes are registered by the
// integrator; see HANDOFF-track-j.md.
package designtokens

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"mime"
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
	Line     int    `json:"line"`
	OldValue string `json:"oldValue"`
	NewValue string `json:"newValue"`
}

// dir returns the project folder, or writes the error response.
func (h *Handler) dir(w http.ResponseWriter, r *http.Request) (string, bool) {
	if h == nil || h.Folders == nil {
		fail(w, http.StatusServiceUnavailable, "design tools unavailable")
		return "", false
	}
	id := r.PathValue("id")
	if id == "" {
		fail(w, http.StatusBadRequest, "project id required")
		return "", false
	}
	folder, err := h.Folders.StartFolder(r.Context(), id)
	if err != nil {
		if errors.Is(err, projects.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
			fail(w, http.StatusNotFound, "project folder not found")
		} else {
			slog.Error("design: resolve project folder", "project", id, "error", err)
			fail(w, http.StatusInternalServerError, "could not resolve project folder")
		}
		return "", false
	}
	if folder == nil || folder.Path == "" {
		fail(w, http.StatusNotFound, "project folder not found")
		return "", false
	}
	return folder.Path, true
}

func fail(w http.ResponseWriter, status int, msg string) {
	httpapi.WriteError(w, status, errors.New(msg))
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		fail(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if err == nil {
		if _, err2 := dec.Token(); err2 != io.EOF {
			err = errors.New("trailing data")
			if mbe := new(http.MaxBytesError); errors.As(err2, &mbe) {
				err = err2
			}
		}
	}
	if err != nil {
		if mbe := new(http.MaxBytesError); errors.As(err, &mbe) {
			fail(w, http.StatusRequestEntityTooLarge, "request body too large")
		} else {
			fail(w, http.StatusBadRequest, "invalid JSON body")
		}
		return false
	}
	return true
}

func (h *Handler) scope(r *http.Request) (*http.Request, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	return r.WithContext(ctx), cancel
}

// GetTokens handles GET /v1/di/projects/{id}/design/tokens.
func (h *Handler) GetTokens(w http.ResponseWriter, r *http.Request) {
	if h == nil {
		fail(w, http.StatusServiceUnavailable, "design tools unavailable")
		return
	}
	r, cancel := h.scope(r)
	defer cancel()
	dir, ok := h.dir(w, r)
	if !ok {
		return
	}
	tokens, truncated, err := dt.Scan(r.Context(), dir)
	if err != nil {
		writeErr(w, err)
		return
	}
	if tokens == nil {
		tokens = []dt.Token{}
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"tokens": tokens, "truncated": truncated})
}

// PutToken handles PUT /v1/di/projects/{id}/design/tokens.
func (h *Handler) PutToken(w http.ResponseWriter, r *http.Request) {
	if h == nil {
		fail(w, http.StatusServiceUnavailable, "design tools unavailable")
		return
	}
	r, cancel := h.scope(r)
	defer cancel()
	dir, ok := h.dir(w, r)
	if !ok {
		return
	}
	var req updateRequest
	if !decode(w, r, &req) {
		return
	}
	diff, err := dt.Update(dir, req.File, req.Name, req.Selector, req.Line, req.OldValue, req.NewValue)
	if err != nil {
		writeErr(w, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"diff": diff})
}

// Inspect handles POST /v1/di/projects/{id}/design/inspect.
func (h *Handler) Inspect(w http.ResponseWriter, r *http.Request) {
	if h == nil {
		fail(w, http.StatusServiceUnavailable, "design tools unavailable")
		return
	}
	r, cancel := h.scope(r)
	defer cancel()
	dir, ok := h.dir(w, r)
	if !ok {
		return
	}
	var el inspect.Element
	if !decode(w, r, &el) {
		return
	}
	res, err := inspect.Locate(r.Context(), dir, el)
	if err != nil {
		writeErr(w, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, res)
}

// writeErr maps sentinels to fixed messages; details are logged only.
func writeErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, dt.ErrConflict):
		fail(w, http.StatusConflict, "value changed since it was read")
	case errors.Is(err, dt.ErrNotFound):
		fail(w, http.StatusNotFound, "declaration not found")
	case errors.Is(err, dt.ErrOutsideRoot), errors.Is(err, inspect.ErrOutsideRoot):
		fail(w, http.StatusBadRequest, "path outside project folder")
	case errors.Is(err, dt.ErrInvalid), errors.Is(err, inspect.ErrInvalid):
		slog.Debug("design: invalid input", "error", err)
		fail(w, http.StatusBadRequest, "invalid input")
	case errors.Is(err, fs.ErrNotExist):
		fail(w, http.StatusNotFound, "project folder not found")
	default:
		slog.Error("design: request failed", "error", err)
		fail(w, http.StatusInternalServerError, "internal error")
	}
}
