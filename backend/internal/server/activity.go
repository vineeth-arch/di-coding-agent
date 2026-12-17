package server

import (
	"fmt"
	"net/http"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

// writeSessionActivity serves GET /v1/sessions/{id}/activity. Lane B implements it.
func (s *Server) writeSessionActivity(w http.ResponseWriter, r *http.Request, session storage.Session) {
	writeError(w, http.StatusNotImplemented, fmt.Errorf("session activity is not implemented"))
}

// writeSessionTranscriptMarkdown serves GET /v1/sessions/{id}/transcript?format=markdown. Lane B implements it.
func (s *Server) writeSessionTranscriptMarkdown(w http.ResponseWriter, r *http.Request, session storage.Session) {
	writeError(w, http.StatusNotImplemented, fmt.Errorf("markdown transcript is not implemented"))
}
