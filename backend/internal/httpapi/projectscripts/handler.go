// Package projectscripts serves a thread's project commands.
package projectscripts

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"

	"github.com/gluonfield/jaz/backend/internal/httpapi"
	"github.com/gluonfield/jaz/backend/internal/projectscripts"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

type Handler struct{ Service *projectscripts.Service }

type request struct {
	Folder string `json:"folder"`
	ID     string `json:"id"`
	Text   string `json:"text"`
}

// Routes are the handlers by mux pattern.
func (h Handler) Routes() map[string]http.HandlerFunc {
	const base = "/v1/di/project-scripts/{session}"
	return map[string]http.HandlerFunc{
		"GET " + base:               h.overview,
		"PUT " + base:               h.save,
		"POST " + base + "/approve": h.approve,
		"POST " + base + "/start":   h.start,
		"POST " + base + "/stop":    h.stop,
		"GET " + base + "/output":   h.output,
	}
}

func (h Handler) overview(w http.ResponseWriter, r *http.Request) {
	o, err := h.Service.Overview(r.Context(), r.PathValue("session"), r.URL.Query().Get("folder"))
	reply(w, o, err)
}

func (h Handler) save(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Folder string `json:"folder"`
		projectscripts.Saved
	}
	if decode(w, r, &body) {
		reply(w, nil, h.Service.Save(r.Context(), r.PathValue("session"), body.Folder, body.Saved))
	}
}

func (h Handler) approve(w http.ResponseWriter, r *http.Request) {
	var body request
	if decode(w, r, &body) {
		reply(w, nil, h.Service.Approve(r.Context(), r.PathValue("session"), body.Folder, body.ID, body.Text))
	}
}

func (h Handler) start(w http.ResponseWriter, r *http.Request) {
	var body request
	if decode(w, r, &body) {
		run, err := h.Service.StartCommand(r.Context(), r.PathValue("session"), body.Folder, body.ID)
		reply(w, run, err)
	}
}

func (h Handler) stop(w http.ResponseWriter, r *http.Request) {
	var body request
	if decode(w, r, &body) {
		reply(w, nil, h.Service.StopCommand(r.Context(), r.PathValue("session"), body.Folder, body.ID))
	}
}

func (h Handler) output(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	out, err := h.Service.Output(r.Context(), r.PathValue("session"), q.Get("folder"), q.Get("id"))
	reply(w, map[string]string{"output": out}, err)
}

// decode requires a JSON content type, which a website cannot send here
// without a preflight.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		httpapi.WriteError(w, http.StatusUnsupportedMediaType, errors.New("Content-Type must be application/json"))
		return false
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(v); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return false
	}
	return true
}

// reply writes v, or nothing when v is nil, or the status err maps to.
func reply(w http.ResponseWriter, v any, err error) {
	var unapproved *projectscripts.ApprovalError
	status := http.StatusInternalServerError
	switch {
	case err == nil && v == nil:
		w.WriteHeader(http.StatusNoContent)
		return
	case err == nil:
		httpapi.WriteJSON(w, http.StatusOK, v)
		return
	case errors.As(err, &unapproved):
		httpapi.WriteJSON(w, http.StatusConflict, map[string]string{
			"error": err.Error(), "code": "approval_required", "folder": unapproved.Folder, "text": unapproved.Text,
		})
		return
	case errors.Is(err, projectscripts.ErrTooMany):
		status = http.StatusConflict
	case errors.Is(err, projectscripts.ErrRefused):
		status = http.StatusBadRequest
	case errors.Is(err, projectscripts.ErrUnknownCommand), errors.Is(err, storage.ErrSessionNotFound):
		status = http.StatusNotFound
	}
	httpapi.WriteError(w, status, err)
}
