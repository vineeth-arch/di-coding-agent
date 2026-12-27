package server

import (
	"errors"
	"net/http"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

// Claude Code parity routes. Contract only: lane A replaces these bodies.
//   GET  /v1/threads/{id}/checkpoints  -> 200 {"checkpoints":[{"id","message_id","commit_sha","created_at"}]}
//   POST /v1/threads/{id}/rewind       body {"checkpoint_id","restore":"both"|"code"|"conversation"} -> 200 {"thread_id"}
//   PUT  /v1/threads/{id}/pure-mode    body {"enabled":bool} -> 200 {"enabled":bool}
var errParityNotImplemented = errors.New("not implemented")

func (s *Server) listThreadCheckpoints(w http.ResponseWriter, _ *http.Request, _ storage.Session) {
	writeError(w, http.StatusNotImplemented, errParityNotImplemented)
}

func (s *Server) rewindThread(w http.ResponseWriter, _ *http.Request, _ storage.Session) {
	writeError(w, http.StatusNotImplemented, errParityNotImplemented)
}

func (s *Server) setThreadPureMode(w http.ResponseWriter, _ *http.Request, _ storage.Session) {
	writeError(w, http.StatusNotImplemented, errParityNotImplemented)
}
