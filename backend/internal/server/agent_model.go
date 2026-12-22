package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

var errTurnActive = errors.New("wait for the current reply to finish")

// handleSessionAgentModel changes an idle thread's model. Picking another
// agent hands the conversation over: the new agent continues from a bounded
// summary of the thread, the same handover automatic failover uses.
func (s *Server) handleSessionAgentModel(w http.ResponseWriter, r *http.Request, session storage.Session) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusNotFound, errors.New("not found"))
		return
	}
	var req struct {
		Agent           string `json:"agent"`
		Model           string `json:"model"`
		ModelProvider   string `json:"model_provider"`
		ReasoningEffort string `json:"reasoning_effort"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if s.ACP == nil || session.RuntimeRef == nil {
		writeError(w, http.StatusBadRequest, errors.New("this thread has no agent to switch"))
		return
	}
	if session.Turn != nil || len(session.QueuedMessages) > 0 {
		writeError(w, http.StatusConflict, errTurnActive)
		return
	}
	choice := acp.SpawnRequest{
		ACPAgent:        acp.CanonicalAgentName(strings.TrimSpace(req.Agent)),
		Model:           strings.TrimSpace(req.Model),
		ModelProvider:   strings.TrimSpace(req.ModelProvider),
		ReasoningEffort: strings.TrimSpace(req.ReasoningEffort),
	}
	current := acp.CanonicalAgentName(session.RuntimeRef.Agent)
	if choice.ACPAgent == "" {
		choice.ACPAgent = current
	}
	ctx, cancel := serverActionContext()
	defer cancel()
	if choice.ACPAgent == current && (choice.ModelProvider == "" || choice.ModelProvider == session.ModelProvider) {
		if err := s.ACP.SetIdleThreadModel(ctx, session.ID, choice); err != nil {
			writeError(w, http.StatusConflict, err)
			return
		}
	} else if err := s.handOver(ctx, session, choice); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	updated, err := s.Store.LoadSession(session.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.publishSessionChanged(session.ID)
	writeJSON(w, http.StatusOK, updated)
}

// handOver moves the thread to another agent with the conversation's context.
// Once the switch has committed, later failures are logged rather than
// reported, so the caller never retries a switch that already happened.
func (s *Server) handOver(ctx context.Context, session storage.Session, choice acp.SpawnRequest) error {
	if s.AutoFailover == nil {
		return errors.New("switching agents is unavailable")
	}
	if fresh, err := s.Store.LoadSession(session.ID); err != nil {
		return err
	} else if fresh.Turn != nil || len(fresh.QueuedMessages) > 0 {
		return errTurnActive
	}
	prompt, err := s.AutoFailover.Handover(ctx, session, choice)
	if err != nil {
		after, loadErr := s.Store.LoadSession(session.ID)
		if loadErr != nil || after.RuntimeRef == nil || acp.CanonicalAgentName(after.RuntimeRef.Agent) != choice.ACPAgent ||
			(choice.ModelProvider != "" && after.ModelProvider != choice.ModelProvider) ||
			(choice.Model != "" && after.Model != choice.Model) ||
			(after.RuntimeRef.Agent == session.RuntimeRef.Agent && after.ModelProvider == session.ModelProvider && after.Model == session.Model) {
			return err
		}
		s.logger().Warn("agent switched but handover did not finish", "session", session.ID, "agent", choice.ACPAgent, "error", err)
		return nil
	}
	if prompt == "" {
		return nil
	}
	if err := s.QueueInternalTurn(ctx, storage.TurnDelivery{SessionID: session.ID, Message: storage.NewInternalQueuedMessage(prompt)}); err != nil {
		s.logger().Warn("queue handover context", "session", session.ID, "agent", choice.ACPAgent, "error", err)
	}
	return nil
}
