package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

// Claude Code parity routes.
//
//	GET  /v1/threads/{id}/checkpoints  -> 200 {"checkpoints":[{"id","message_id","commit_sha","created_at"}]}
//	POST /v1/threads/{id}/rewind       body {"checkpoint_id","restore":"both"|"code"|"conversation"} -> 200 {"thread_id"}
//	PUT  /v1/threads/{id}/pure-mode    body {"enabled":bool} -> 200 {"enabled":bool}
var errParityNotImplemented = errors.New("not implemented")

// parityStore is what the routes need beyond storage.Store; the sqlite store
// implements it.
type parityStore interface {
	acp.CheckpointStore
	ListThreadCheckpoints(threadID string) ([]storage.ThreadCheckpoint, error)
	SetThreadPureMode(threadID string, enabled bool) error
}

// ThreadForker forks a thread's conversation at a checkpoint into a new thread
// (ACP session/fork with acp.ForkMeta). The ACP manager implements it; until
// it does, conversation rewinds answer 501.
type ThreadForker interface {
	ForkThread(ctx context.Context, threadID, messageID string) (newThreadID string, err error)
}

func (s *Server) listThreadCheckpoints(w http.ResponseWriter, _ *http.Request, session storage.Session) {
	store, ok := s.Store.(parityStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, errParityNotImplemented)
		return
	}
	checkpoints, err := store.ListThreadCheckpoints(session.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"checkpoints": checkpoints})
}

func (s *Server) rewindThread(w http.ResponseWriter, r *http.Request, session storage.Session) {
	store, ok := s.Store.(parityStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, errParityNotImplemented)
		return
	}
	if session.ActiveTurnID() != "" || session.Status == storage.StatusRunning {
		writeError(w, http.StatusConflict, errors.New("thread has a turn in progress"))
		return
	}
	var body struct {
		CheckpointID string `json:"checkpoint_id"`
		Restore      string `json:"restore"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	code, conversation := body.Restore == "code" || body.Restore == "both", body.Restore == "conversation" || body.Restore == "both"
	if !code && !conversation {
		writeError(w, http.StatusBadRequest, errors.New(`restore must be "both", "code" or "conversation"`))
		return
	}
	checkpoints, err := store.ListThreadCheckpoints(session.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	var checkpoint *storage.ThreadCheckpoint
	for i := range checkpoints {
		if checkpoints[i].ID == body.CheckpointID {
			checkpoint = &checkpoints[i]
		}
	}
	if checkpoint == nil {
		writeError(w, http.StatusNotFound, errors.New("checkpoint not found"))
		return
	}
	forker, _ := s.ACP.(ThreadForker)
	if conversation && forker == nil {
		writeError(w, http.StatusNotImplemented, errParityNotImplemented)
		return
	}
	cwd, err := sessionCwdValue(session)
	if code && err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if code {
		if err := acp.CheckCheckpointUsable(store, session.ID, checkpoint.ID); err != nil {
			writeError(w, http.StatusConflict, err)
			return
		}
	}
	// Fork first: if it fails, no file has been touched.
	threadID := session.ID
	if conversation {
		if threadID, err = forker.ForkThread(r.Context(), session.ID, checkpoint.MessageID); err != nil {
			status := http.StatusInternalServerError
			if errors.Is(err, acp.ErrForkUnsupported) {
				status = http.StatusNotImplemented
			} else if errors.Is(err, acp.ErrMessageNotFound) {
				status = http.StatusNotFound
			}
			writeError(w, status, err)
			return
		}
	}
	out := map[string]any{"thread_id": threadID}
	if code {
		res, err := acp.RestoreCheckpointFiles(r.Context(), store, session.ID, cwd, checkpoint.ID)
		if err != nil {
			if conversation {
				s.archiveForkedThread(threadID)
			}
			status := http.StatusInternalServerError
			if errors.Is(err, acp.ErrCheckpointUnusable) {
				status = http.StatusConflict
			}
			writeError(w, status, err)
			return
		}
		out["restored"], out["deleted"] = res.Restored, res.Deleted
	}
	writeJSON(w, http.StatusOK, out)
}

// archiveForkedThread keeps a fork whose file restore failed from lingering as
// an orphan thread.
func (s *Server) archiveForkedThread(id string) {
	if forked, err := s.Store.LoadSession(id); err == nil {
		forked.Archived = true
		_ = s.Store.SaveSession(forked)
	}
}

func (s *Server) setThreadPureMode(w http.ResponseWriter, r *http.Request, session storage.Session) {
	store, ok := s.Store.(parityStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, errParityNotImplemented)
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := store.SetThreadPureMode(session.ID, body.Enabled); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"enabled": body.Enabled})
}

// checkpointBeforeTurn snapshots the thread's working tree right before a
// user turn reaches the agent, keyed by the prompt's client request id (the
// transcript's client_message_id), so rewind can restore code to this point.
// A failure is logged, never blocks the turn.
// ponytail: synchronous with a 15 s cap; move off the send path if large repos make turns feel slow.
func (s *Server) checkpointBeforeTurn(ctx context.Context, session storage.Session, messageID string) {
	store, ok := s.Store.(parityStore)
	if !ok {
		return
	}
	cwd := optionalCwd(session)
	if cwd == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := acp.TakeCheckpoint(ctx, store, session.ID, cwd, messageID); err != nil {
		s.logger().Warn("checkpoint before turn", "thread", session.ID, "error", err)
	}
}
