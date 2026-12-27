package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
	"github.com/gluonfield/jaz/backend/internal/storage/sqlite/generated/threaddb"
)

func (s *Store) SwitchSessionAgent(ctx context.Context, id string, choice storage.AgentSelection) (sessionevents.Event, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return sessionevents.Event{}, err
	}
	defer tx.Rollback()
	event, err := switchSessionAgent(ctx, tx, id, choice, time.Now().UTC())
	if err != nil {
		return sessionevents.Event{}, err
	}
	if err := tx.Commit(); err != nil {
		return sessionevents.Event{}, err
	}
	if session, err := s.LoadSession(id); err == nil {
		s.mirrorSession(session)
	}
	return event, nil
}

func switchSessionAgent(ctx context.Context, tx *sql.Tx, id string, choice storage.AgentSelection, now time.Time) (sessionevents.Event, error) {
	previous, err := threaddb.New(tx).GetThreadSelection(ctx, id)
	if err != nil {
		return sessionevents.Event{}, err
	}
	if choice.Reverted {
		rows, err := threaddb.New(tx).RevertSessionAgent(ctx, threaddb.RevertSessionAgentParams{
			ID: id, Agent: nullDBString(choice.Agent), CredentialProfileID: nullDBString(choice.CredentialProfileID),
			ModelProvider: nullDBString(choice.ModelProvider), Model: nullDBString(choice.Model), ReasoningEffort: nullDBString(choice.ReasoningEffort),
		})
		if err == nil && rows == 0 {
			err = storage.ErrThreadRunning
		}
		return sessionevents.Event{}, err
	}
	rows, err := threaddb.New(tx).SwitchSessionAgent(ctx, threaddb.SwitchSessionAgentParams{
		ID: id, Agent: nullDBString(choice.Agent), CredentialProfileID: nullDBString(choice.CredentialProfileID),
		ModelProvider: nullDBString(choice.ModelProvider), Model: nullDBString(choice.Model), ReasoningEffort: nullDBString(choice.ReasoningEffort),
	})
	if err != nil {
		return sessionevents.Event{}, err
	}
	if rows == 0 {
		return sessionevents.Event{}, storage.ErrThreadRunning
	}
	events := []sessionevents.Event{{SessionID: id, Type: sessionevents.TypeAgentSwitch, Content: choice.Agent, At: now}}
	if choice.PreserveContext {
		events[0].ACP = &sessionevents.ACPEvent{ID: id, Origin: "user_model_change", HandoverOnly: choice.HandoverOnly, Previous: &sessionevents.ACPSelection{
			Agent: previous.Agent, CredentialProfileID: previous.CredentialProfileID, ModelProvider: previous.ModelProvider,
			Model: previous.Model, ReasoningEffort: previous.ReasoningEffort,
		}}
	}
	if _, err := appendSessionEventsIn(ctx, tx, id, now, false, "", events, nil, nil); err != nil {
		return sessionevents.Event{}, err
	}
	return events[0], nil
}

// StageThreadModel stores the selection a thread switches to before its next
// turn starts, replacing any earlier one.
func (s *Store) StageThreadModel(ctx context.Context, id string, choice storage.AgentSelection) error {
	body, err := json.Marshal(choice)
	if err != nil {
		return err
	}
	s.writeMu.Lock()
	rows, err := threaddb.New(s.db).StageThreadModel(ctx, threaddb.StageThreadModelParams{ID: id, Selection: sql.NullString{String: string(body), Valid: true}})
	s.writeMu.Unlock()
	if err == nil && rows == 0 {
		return errors.New("agent thread is unavailable")
	}
	return err
}

// ClearPendingThreadModel drops the selection staged for a thread's next turn.
func (s *Store) ClearPendingThreadModel(ctx context.Context, id string) error {
	s.writeMu.Lock()
	_, err := threaddb.New(s.db).ClearPendingThreadModel(ctx, id)
	s.writeMu.Unlock()
	return err
}

func parsePendingAgent(column sql.NullString) (*storage.AgentSelection, error) {
	if !column.Valid || column.String == "" {
		return nil, nil
	}
	var selection storage.AgentSelection
	if err := json.Unmarshal([]byte(column.String), &selection); err != nil {
		return nil, fmt.Errorf("session pending agent: %w", err)
	}
	return &selection, nil
}
