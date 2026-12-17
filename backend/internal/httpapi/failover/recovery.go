package failover

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/gluonfield/jaz/backend/internal/failover"
	"github.com/gluonfield/jaz/backend/internal/httpapi"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

type checkpointSummary struct {
	SessionID       string                  `json:"session_id"`
	Title           string                  `json:"title"`
	Status          string                  `json:"status"`
	CurrentProvider string                  `json:"current_provider"`
	CurrentModel    string                  `json:"current_model"`
	LastHandoff     *failover.HandoffRecord `json:"last_handoff,omitempty"`
	HandoffCount    int                     `json:"handoff_count"`
	Paused          bool                    `json:"paused"`
	UpdatedAt       time.Time               `json:"updated_at"`
}

func (h Handler) ListCheckpoints(w http.ResponseWriter, r *http.Request) {
	if err := h.Service.CaptureInterrupted(); err != nil {
		httpapi.WriteError(w, 500, err)
		return
	}
	checkpoints, err := h.Service.ListCheckpoints()
	if err != nil {
		httpapi.WriteError(w, 500, err)
		return
	}
	summaries := []checkpointSummary{}
	for _, cp := range checkpoints {
		session, err := h.Sessions.LoadSession(cp.SessionID)
		if err != nil {
			continue
		}
		summary := checkpointSummary{SessionID: cp.SessionID, Title: session.Title, Status: session.Status, CurrentProvider: cp.CurrentProvider, CurrentModel: cp.CurrentModel, HandoffCount: len(cp.HandoffHistory), Paused: failover.ReconcileReason(cp) != "", UpdatedAt: session.UpdatedAt}
		if len(cp.HandoffHistory) > 0 {
			summary.LastHandoff = &cp.HandoffHistory[len(cp.HandoffHistory)-1]
		}
		summaries = append(summaries, summary)
	}
	httpapi.WriteJSON(w, 200, map[string]any{"checkpoints": summaries})
}

func (h Handler) recoveryCheckpoint(w http.ResponseWriter, r *http.Request) (failover.TaskCheckpoint, storage.Session, bool) {
	session, err := h.Sessions.LoadSession(r.PathValue("session"))
	if err != nil {
		httpapi.WriteError(w, 404, err)
		return failover.TaskCheckpoint{}, session, false
	}
	if session.Status == storage.StatusRunning || len(session.QueuedMessages) > 0 {
		httpapi.WriteError(w, 409, fmt.Errorf("thread has active or queued work"))
		return failover.TaskCheckpoint{}, session, false
	}
	cp, err := h.Service.LoadCheckpoint(session.ID)
	if err != nil {
		httpapi.WriteError(w, 404, err)
		return cp, session, false
	}
	if reader, ok := h.Sessions.(storage.MessageRecordReader); ok {
		messages, err := reader.LoadMessageRecords(session.ID)
		if err != nil {
			httpapi.WriteError(w, 500, err)
			return cp, session, false
		}
		cp, err = h.Service.RefreshOperations(session.ID, failover.TranscriptOperations(messages))
		if err != nil {
			httpapi.WriteError(w, 500, err)
			return cp, session, false
		}
	}
	if reason := failover.ReconcileReason(cp); reason != "" {
		httpapi.WriteError(w, 409, fmt.Errorf("%s", reason))
		return cp, session, false
	}
	return cp, session, true
}

func (h Handler) ResumeCheckpoint(w http.ResponseWriter, r *http.Request) {
	cp, _, ok := h.recoveryCheckpoint(w, r)
	if !ok {
		return
	}
	message := storage.NewInternalQueuedMessage(h.Service.RecoveryPrompt(cp))
	message.ID = "checkpoint-resume-" + cp.CheckpointID
	if err := h.Ops.QueueInternalTurn(r.Context(), storage.TurnDelivery{SessionID: cp.SessionID, Message: message}); err != nil {
		httpapi.WriteError(w, 409, err)
		return
	}
	httpapi.WriteJSON(w, 200, map[string]any{"ok": true, "session_id": cp.SessionID})
}

func (h Handler) ForkCheckpoint(w http.ResponseWriter, r *http.Request) {
	cp, session, ok := h.recoveryCheckpoint(w, r)
	if !ok {
		return
	}
	cwd := cp.GitWorktree
	if session.RuntimeRef != nil {
		cwd = session.RuntimeRef.Cwd
		if session.RuntimeRef.ProjectPath != "" {
			cwd = session.RuntimeRef.ProjectPath
		}
	}
	id, err := h.Ops.CreateLocalThread(r.Context(), cwd, cp.CurrentProvider, "Recovery: "+session.Title, h.Service.RecoveryPrompt(cp))
	if err != nil {
		httpapi.WriteError(w, 409, err)
		return
	}
	if _, err = h.Service.ForkCheckpoint(cp.SessionID, id); err != nil {
		httpapi.WriteError(w, 500, fmt.Errorf("thread %s created but checkpoint save failed: %w", id, err))
		return
	}
	httpapi.WriteJSON(w, 201, map[string]any{"ok": true, "session_id": id})
}

func (h Handler) Reconcile(w http.ResponseWriter, r *http.Request) {
	var body struct {
		OperationID string `json:"op_id"`
		Outcome     string `json:"outcome"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, 400, err)
		return
	}
	cp, err := h.Service.Reconcile(r.PathValue("session"), body.OperationID, body.Outcome)
	if err != nil {
		httpapi.WriteError(w, 400, err)
		return
	}
	httpapi.WriteJSON(w, 200, cp)
}
