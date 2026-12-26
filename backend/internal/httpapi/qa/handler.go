// Package qa exposes the QA evidence engine over HTTP.
package qa

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/gluonfield/jaz/backend/internal/httpapi"
	"github.com/gluonfield/jaz/backend/internal/projects"
	"github.com/gluonfield/jaz/backend/internal/qa"
)

// ProjectFolders resolves a project id to the folder its chats run in.
type ProjectFolders interface {
	StartFolder(ctx context.Context, id string) (*projects.StartFolder, error)
}

// Handler serves QA routes. The project folder always comes from the
// project store, never from the client.
type Handler struct {
	Projects ProjectFolders
}

func (h *Handler) folder(w http.ResponseWriter, r *http.Request) (string, bool) {
	if h.Projects == nil {
		httpapi.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "projects_unavailable"})
		return "", false
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		httpapi.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "project id is required"})
		return "", false
	}
	f, err := h.Projects.StartFolder(r.Context(), id)
	if err != nil {
		httpapi.WriteJSON(w, http.StatusNotFound, map[string]string{"error": "project_not_found"})
		return "", false
	}
	if f == nil || f.Path == "" {
		httpapi.WriteJSON(w, http.StatusConflict, map[string]string{"error": "project_has_no_folder"})
		return "", false
	}
	return f.Path, true
}

// Suites reports detected suites without running anything.
func (h *Handler) Suites(w http.ResponseWriter, r *http.Request) {
	dir, ok := h.folder(w, r)
	if !ok {
		return
	}
	suites, err := qa.Detect(dir)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"suites": suites})
}

// Run runs the project's suites and returns the evidence bundle. Failing
// tests are a 200; a client disconnect cancels the run.
func (h *Handler) Run(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Suites         []string `json:"suites"`
		TimeoutSeconds int      `json:"timeout_seconds"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		httpapi.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	dir, ok := h.folder(w, r)
	if !ok {
		return
	}
	if err := qa.ValidateSuiteNames(body.Suites); err != nil {
		httpapi.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown_suite", "message": err.Error()})
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	release, ok := qa.TryLock(id)
	if !ok {
		httpapi.WriteJSON(w, http.StatusConflict, map[string]string{"error": "qa_run_in_progress"})
		return
	}
	defer release()

	suites, err := qa.Detect(dir)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, err)
		return
	}
	if suites, err = qa.FilterSuites(body.Suites, suites); err != nil {
		httpapi.WriteJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "no_matching_suite", "message": err.Error()})
		return
	}
	timeout := body.TimeoutSeconds
	if timeout <= 0 {
		timeout = 600
	}
	timeout = min(max(timeout, 1), 1800)
	res, err := qa.Run(r.Context(), dir, suites, qa.Options{Timeout: time.Duration(timeout) * time.Second})
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, err)
		return
	}
	bundle, err := qa.Evidence(r.Context(), dir, res)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{
		"suites": suites, "result": res, "evidence": bundle, "markdown": bundle.Markdown(),
	})
}

// DebugPrompt wraps an evidence bundle's markdown in the shared debug-agent
// prompt so the UI and backend use one source of instructions.
func (h *Handler) DebugPrompt(w http.ResponseWriter, r *http.Request) {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		httpapi.WriteJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "content type must be application/json"})
		return
	}
	var body struct {
		Markdown string `json:"markdown"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			httpapi.WriteJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "body too large"})
			return
		}
		httpapi.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if strings.TrimSpace(body.Markdown) == "" {
		httpapi.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "markdown is required"})
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]string{"prompt": qa.DebugPrompt(body.Markdown)})
}
