package server

import (
	"fmt"
	"mime"
	"net/http"
	"regexp"
	"strings"

	"github.com/gluonfield/jaz/backend/internal/failover"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
	"github.com/gluonfield/jaz/backend/internal/threads"
)

var unsafeFilename = regexp.MustCompile(`[^A-Za-z0-9._ -]+`)

func (s *Server) sessionRecords(w http.ResponseWriter, session storage.Session) ([]storage.Message, bool) {
	recordStore, ok := s.Store.(messageRecordStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, fmt.Errorf("session store does not support transcripts"))
		return nil, false
	}
	records, err := recordStore.LoadMessageRecords(session.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return nil, false
	}
	return records, true
}

// writeSessionActivity serves GET /v1/sessions/{id}/activity from every stored record and event.
func (s *Server) writeSessionActivity(w http.ResponseWriter, r *http.Request, session storage.Session) {
	records, ok := s.sessionRecords(w, session)
	if !ok {
		return
	}
	events, ok := s.sessionEvents(w, session)
	if !ok {
		return
	}
	activity := threads.BuildActivity(records, events)
	switch session.Status {
	case storage.StatusError:
		activity.StoppedReason = "error"
	case storage.StatusInterrupted:
		activity.StoppedReason = "interrupted"
	default:
		msgs := threads.TranscriptFromRecords(records, 0)
		for i := len(msgs) - 1; i >= 0; i-- {
			if msgs[i].Role == "assistant" {
				if failover.IsLimitMessage(msgs[i].Text) {
					activity.StoppedReason = "limit"
				}
				break
			}
		}
	}
	writeJSON(w, http.StatusOK, activity)
}

// writeSessionTranscriptMarkdown serves GET /v1/sessions/{id}/transcript?format=markdown.
func (s *Server) writeSessionTranscriptMarkdown(w http.ResponseWriter, r *http.Request, session storage.Session) {
	records, ok := s.sessionRecords(w, session)
	if !ok {
		return
	}
	events, ok := s.sessionEvents(w, session)
	if !ok {
		return
	}
	name := strings.TrimSpace(unsafeFilename.ReplaceAllString(session.Title, ""))
	if name == "" {
		name = "thread"
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	// FormatMediaType escapes quotes and RFC 2231-encodes non-ASCII titles.
	w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": name + ".md"}))
	_, _ = w.Write([]byte(threads.TranscriptMarkdown(session, records, events, session.Status == storage.StatusRunning)))
}

// sessionEvents loads every event: ACP threads keep tool calls and plans only there.
func (s *Server) sessionEvents(w http.ResponseWriter, session storage.Session) ([]sessionevents.Event, bool) {
	reader, ok := s.Store.(storage.SessionEventReader)
	if !ok {
		return nil, true
	}
	events, err := reader.LoadSessionEvents(session.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return nil, false
	}
	return events, true
}
