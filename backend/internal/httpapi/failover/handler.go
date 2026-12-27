package failover

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/gluonfield/jaz/backend/internal/diops"
	"github.com/gluonfield/jaz/backend/internal/failover"
	"github.com/gluonfield/jaz/backend/internal/httpapi"
	"github.com/gluonfield/jaz/backend/internal/redact"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

// SessionLoader reads thread metadata for the recovery views.
type SessionLoader interface {
	LoadSession(id string) (storage.Session, error)
}

type Handler struct {
	Service  *failover.Service
	Ops      diops.Ops
	Sessions SessionLoader
	Settings storage.SettingsStorage
}

func (h Handler) GetPolicy(w http.ResponseWriter, r *http.Request) {
	httpapi.WriteJSON(w, http.StatusOK, h.Service.Policy())
}

func (h Handler) SavePolicy(w http.ResponseWriter, r *http.Request) {
	// A client that does not send the switch leaves it as it is.
	body := failover.RoutingPolicy{ResumeAfterReset: h.Service.Policy().ResumeAfterReset}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	saved, err := h.Service.SavePolicy(body)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, saved)
}

func (h Handler) Handoff(w http.ResponseWriter, r *http.Request) {
	var body failover.HandoffRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	res, err := h.Service.ExecuteHandoff(r.Context(), body)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, res)
}

func (h Handler) GetCheckpoint(w http.ResponseWriter, r *http.Request) {
	cp, err := h.Service.LoadCheckpoint(r.PathValue("session"))
	if err != nil {
		httpapi.WriteError(w, http.StatusNotFound, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, cp)
}

func (h Handler) ExportCheckpoint(w http.ResponseWriter, r *http.Request) {
	session, err := h.Sessions.LoadSession(r.PathValue("session"))
	if err != nil {
		httpapi.WriteError(w, http.StatusNotFound, err)
		return
	}
	var msgs []storage.Message
	if reader, ok := h.Sessions.(storage.MessageRecordReader); ok {
		if msgs, err = reader.LoadMessageRecords(session.ID); err != nil {
			httpapi.WriteError(w, http.StatusInternalServerError, err)
			return
		}
	}
	cp := failover.CheckpointFromTranscript(session, msgs)
	if stored, err := h.Service.LoadCheckpoint(session.ID); err == nil {
		cp.CheckpointID, cp.HandoffHistory, cp.Constraints = stored.CheckpointID, stored.HandoffHistory, stored.Constraints
		cp.CompletedTasks, cp.OpenTasks, cp.FilesChanged = stored.CompletedTasks, stored.OpenTasks, stored.FilesChanged
		cp.GitBranch, cp.UncommittedChanges, cp.TestResults = stored.GitBranch, stored.UncommittedChanges, stored.TestResults
		cp.PendingToolOps = failover.MergeOperations(cp.PendingToolOps, stored.PendingToolOps)
	}
	if r.URL.Query().Get("format") == "json" {
		httpapi.WriteJSON(w, http.StatusOK, cp)
		return
	}
	var b strings.Builder
	if session.Status == storage.StatusRunning {
		b.WriteString("> Exported while a turn was in progress; the last reply may be incomplete.\n\n")
	}
	b.WriteString(h.Service.ExportHandoffMarkdown(cp))
	if len(cp.PendingToolOps) > 0 {
		b.WriteString("\n## Tool Operations\n")
		for _, op := range cp.PendingToolOps {
			state := op.Status
			if op.Reconciled != "" {
				state = "reconciled: " + op.Reconciled
			}
			fmt.Fprintf(&b, "- `%s` (%s)", op.Tool, state)
			if op.Consequential {
				b.WriteString(" [consequential]")
			}
			b.WriteString(": " + redact.Text(op.Command) + "\n")
		}
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(b.String()))
}
