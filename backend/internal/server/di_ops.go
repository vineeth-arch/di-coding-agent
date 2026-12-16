package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	sessionsapi "github.com/gluonfield/jaz/backend/internal/httpapi/sessions"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

// These methods satisfy diops.Ops so DI services can drive threads without
// importing the server package.

// CreateLocalThread reuses the canonical thread-create handler in process, so
// DI-created threads get exactly the same validation and spawn path as the UI.
func (s *Server) CreateLocalThread(ctx context.Context, cwd, agent, title, prompt string) (string, error) {
	req := sessionsapi.ThreadCreateRequest{
		CreateRequest:  sessionsapi.CreateRequest{Title: title, Agent: agent, Directory: cwd},
		InitialMessage: &sessionsapi.ThreadPrompt{Text: prompt},
	}
	body, err := json.Marshal(req)
	if err != nil {
		return "", err
	}
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/threads", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.createCanonicalThread(w, r)
	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		return "", fmt.Errorf("create thread: %s", strings.TrimSpace(w.Body.String()))
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.ID == "" {
		return "", fmt.Errorf("create thread: unexpected response %s", strings.TrimSpace(w.Body.String()))
	}
	return out.ID, nil
}

// PostNotice appends a visible assistant notice that does not start a turn.
func (s *Server) PostNotice(sessionID, text string) error {
	appender, ok := s.Store.(storage.MessageRecordAppender)
	if !ok {
		return fmt.Errorf("message store does not support notices")
	}
	msg := storage.Message{
		Role:      "assistant",
		Content:   text,
		Blocks:    []storage.Block{{Type: storage.BlockTypeText, Text: text}},
		CreatedAt: time.Now().UTC(),
	}
	if err := appender.AppendMessageRecords(sessionID, msg); err != nil {
		return err
	}
	s.publishMessagesChanged(sessionID)
	return nil
}

func (s *Server) RefreshMCP() { s.refreshMCP() }

func (s *Server) ActiveWorkspaceID() string { return s.activeWorkspaceID() }
