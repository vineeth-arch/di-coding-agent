// Package compare serves the records of one prompt sent to several models.
package compare

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strconv"

	"github.com/gluonfield/jaz/backend/internal/compare"
	"github.com/gluonfield/jaz/backend/internal/httpapi"
)

type Handler struct{ Service *compare.Service }

// Routes are the handlers by mux pattern.
func (h Handler) Routes() map[string]http.HandlerFunc {
	const base = "/v1/di/compare"
	return map[string]http.HandlerFunc{
		"GET " + base:                           h.list,
		"POST " + base:                          h.create,
		"GET " + base + "/{id}":                 h.get,
		"PUT " + base + "/{id}/choices/{index}": h.setChoice,
		"PUT " + base + "/{id}/kept":            h.keep,
	}
}

func (h Handler) list(w http.ResponseWriter, r *http.Request) {
	records, err := h.Service.List(r.URL.Query().Get("thread"))
	reply(w, records, err)
}

func (h Handler) get(w http.ResponseWriter, r *http.Request) {
	record, err := h.Service.Get(r.PathValue("id"))
	reply(w, record, err)
}

func (h Handler) create(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID        string           `json:"id"`
		Prompt    string           `json:"prompt"`
		Directory string           `json:"directory"`
		Choices   []compare.Choice `json:"choices"`
	}
	if decode(w, r, &body) {
		record, err := h.Service.Create(r.Context(), body.ID, body.Prompt, body.Directory, body.Choices)
		reply(w, record, err)
	}
}

func (h Handler) setChoice(w http.ResponseWriter, r *http.Request) {
	index, err := strconv.Atoi(r.PathValue("index"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	var body struct {
		ThreadID string `json:"thread_id"`
		Error    string `json:"error"`
	}
	if decode(w, r, &body) {
		record, err := h.Service.SetChoice(r.PathValue("id"), index, body.ThreadID, body.Error)
		reply(w, record, err)
	}
}

func (h Handler) keep(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ThreadID string `json:"thread_id"`
	}
	if decode(w, r, &body) {
		record, err := h.Service.Keep(r.PathValue("id"), body.ThreadID)
		reply(w, record, err)
	}
}

// decode requires a JSON content type, which a website cannot send here
// without a preflight.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		httpapi.WriteError(w, http.StatusUnsupportedMediaType, errors.New("Content-Type must be application/json"))
		return false
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return false
	}
	return true
}

func reply(w http.ResponseWriter, v any, err error) {
	status := http.StatusInternalServerError
	switch {
	case err == nil:
		httpapi.WriteJSON(w, http.StatusOK, v)
		return
	case errors.Is(err, compare.ErrRefused):
		status = http.StatusBadRequest
	case errors.Is(err, compare.ErrNotFound):
		status = http.StatusNotFound
	}
	httpapi.WriteError(w, status, err)
}
