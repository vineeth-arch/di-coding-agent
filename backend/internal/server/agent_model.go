package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/sessionview"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

// handleSessionAgentModel saves a selection for the next turn without changing a running reply.
func (s *Server) handleSessionAgentModel(w http.ResponseWriter, r *http.Request, session storage.Session) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusNotFound, errors.New("not found"))
		return
	}
	var req struct {
		HandoverOnly    bool   `json:"handover_only"`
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
	defer s.lockPromptAdmission(session.ID)()
	defer s.lockSession(session.ID)()
	currentSession, err := s.Store.LoadSession(session.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	session = currentSession
	choice := acp.SpawnRequest{
		HandoverOnly:    req.HandoverOnly,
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
	// Re-picking the current model clears a pending change, so it must work
	// even when that model's server is down; every other pick is preflighted.
	keepsCurrent := choice.ACPAgent == current && choice.Model == session.Model &&
		(choice.ModelProvider == "" || choice.ModelProvider == session.ModelProvider)
	if !keepsCurrent {
		if check := s.preflightAgentModel(ctx, session, choice); !check.OK {
			writeError(w, http.StatusConflict, errors.New(strings.TrimSpace(check.Reason+" "+check.Fix)))
			return
		}
	}
	if err := s.ACP.SetThreadModel(ctx, session.ID, choice); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	updated, err := s.Store.LoadSession(session.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.publishSessionChanged(session.ID)
	writeJSON(w, http.StatusOK, sessionview.Public(updated))
}
