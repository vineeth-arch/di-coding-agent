// Package chatimport serves the import of old Claude Code and Codex chats.
package chatimport

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"time"

	"github.com/gluonfield/jaz/backend/internal/chatimport"
	"github.com/gluonfield/jaz/backend/internal/httpapi"
)

type Handler struct{ Service *chatimport.Service }

type chat struct {
	ID       string    `json:"id"`
	Agent    string    `json:"agent"`
	Title    string    `json:"title"`
	Folder   string    `json:"folder"`
	Date     time.Time `json:"date"`
	Messages int       `json:"messages"`
	More     bool      `json:"more,omitempty"`
	ThreadID string    `json:"thread_id,omitempty"`
}

type result struct {
	ID           string `json:"id"`
	ThreadID     string `json:"thread_id,omitempty"`
	Already      bool   `json:"already,omitempty"`
	SkippedLines int    `json:"skipped_lines,omitempty"`
	Error        string `json:"error,omitempty"`
}

// Routes are the handlers by mux pattern.
func (h Handler) Routes() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /v1/di/chat-import":  h.list,
		"POST /v1/di/chat-import": h.create,
	}
}

func (h Handler) list(w http.ResponseWriter, r *http.Request) {
	chats, next, err := h.Service.List(r.Context(), r.URL.Query().Get("q"), r.URL.Query().Get("cursor"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	out := make([]chat, len(chats))
	for i, c := range chats {
		out[i] = chat(c)
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"chats": out, "next_cursor": next})
}

func (h Handler) create(w http.ResponseWriter, r *http.Request) {
	// A JSON content type keeps other websites from posting here.
	if kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); kind != "application/json" {
		httpapi.WriteError(w, http.StatusUnsupportedMediaType, errors.New("body must be application/json"))
		return
	}
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	results, err := h.Service.Import(r.Context(), body.IDs)
	switch {
	case errors.Is(err, chatimport.ErrUnknownChat):
		httpapi.WriteError(w, http.StatusNotFound, err)
		return
	case err != nil:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
		return
	}
	out := make([]result, len(results))
	for i, got := range results {
		out[i] = result{ID: got.ID, ThreadID: got.ThreadID, Already: got.Already, SkippedLines: got.SkippedLines}
		if got.Err != nil {
			out[i].Error = got.Err.Error()
		}
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"results": out})
}
