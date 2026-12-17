package failover

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

// Missing results are uncertain, including empty results: the transcript does
// not distinguish a completed empty response from a call interrupted in flight.
func TranscriptOperations(messages []storage.Message) []ToolOperation {
	var ops []ToolOperation
	for _, message := range messages {
		for _, block := range message.Blocks {
			if block.Type != storage.BlockTypeTool {
				continue
			}
			status := "completed"
			if block.Result == "" {
				status = "uncertain"
			}
			id := block.ID
			if id == "" {
				id = fmt.Sprintf("message-%d-tool-%d", message.Seq, len(ops))
			}
			ops = append(ops, ToolOperation{ID: id, Tool: block.Name, Command: block.InputJSON, Status: status,
				Consequential: IsConsequentialCommand(block.InputJSON) || containsAny(strings.ToLower(block.Name), "send", "publish", "deploy", "delete", "payment", "purchase", "transfer", "push")})
		}
	}
	return ops
}

func MergeOperations(current, stored []ToolOperation) []ToolOperation {
	out := append([]ToolOperation(nil), current...)
	for _, old := range stored {
		index := slices.IndexFunc(out, func(op ToolOperation) bool { return op.ID == old.ID })
		if index < 0 {
			out = append(out, old)
		} else if old.Reconciled != "" {
			out[index].Reconciled = old.Reconciled
		}
	}
	return out
}

func ReconcileReason(cp TaskCheckpoint) string {
	for _, op := range cp.PendingToolOps {
		if op.Reconciled == "" && op.Status != "completed" && (op.Consequential || IsConsequentialCommand(op.Command)) {
			return fmt.Sprintf("Uncertain consequential operation %q (%s) must be reconciled before continuing.", op.Tool, op.ID)
		}
	}
	return ""
}

func (s *Service) Reconcile(sessionID, operationID, outcome string) (TaskCheckpoint, error) {
	if outcome != "done" && outcome != "not_done" {
		return TaskCheckpoint{}, fmt.Errorf("outcome must be done or not_done")
	}
	mu := s.sessionLock(sessionID)
	mu.Lock()
	defer mu.Unlock()
	cp, err := s.LoadCheckpoint(sessionID)
	if err != nil {
		return cp, err
	}
	for i := range cp.PendingToolOps {
		if cp.PendingToolOps[i].ID == operationID {
			cp.PendingToolOps[i].Reconciled = outcome
			return s.saveCheckpoint(cp)
		}
	}
	return cp, fmt.Errorf("operation not found")
}

func (s *Service) RecoveryPrompt(cp TaskCheckpoint) string {
	return buildBoundedPrompt(cp, s.Policy().Allowlist)
}

func (s *Service) ListCheckpoints() ([]TaskCheckpoint, error) {
	settings, err := s.store.ListSettings(settingsNamespace)
	if err != nil {
		return nil, err
	}
	checkpoints := []TaskCheckpoint{}
	for _, setting := range settings {
		if !strings.HasPrefix(setting.Key, checkpointPrefix) {
			continue
		}
		var cp TaskCheckpoint
		if err := json.Unmarshal(setting.Value, &cp); err != nil {
			return nil, err
		}
		checkpoints = append(checkpoints, cp)
	}
	slices.SortFunc(checkpoints, func(a, b TaskCheckpoint) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return checkpoints, nil
}

func (s *Service) RefreshOperations(sessionID string, ops []ToolOperation) (TaskCheckpoint, error) {
	return s.UpdateCheckpoint(sessionID, func(cp *TaskCheckpoint) { cp.PendingToolOps = MergeOperations(ops, cp.PendingToolOps) })
}

// CaptureInterrupted preserves restart failures even when no provider switch
// had previously created a checkpoint. It never schedules a turn.
func (s *Service) CaptureInterrupted() error {
	sessions, ok := s.store.(interface {
		ListSessions(storage.SessionFilter) ([]storage.Session, error)
	})
	if !ok {
		return nil
	}
	reader, ok := s.store.(storage.MessageRecordReader)
	if !ok {
		return nil
	}
	list, err := sessions.ListSessions(storage.SessionFilter{IncludeChildren: true, IncludeSourced: true})
	if err != nil {
		return err
	}
	for _, session := range list {
		if session.Status != storage.StatusInterrupted && session.Status != storage.StatusError {
			continue
		}
		_, checkpointErr := s.LoadCheckpoint(session.ID)
		if checkpointErr != nil && !errors.Is(checkpointErr, storage.ErrSettingNotFound) {
			return checkpointErr
		}
		messages, err := reader.LoadMessageRecords(session.ID)
		if err != nil {
			return err
		}
		if checkpointErr == nil {
			if _, err := s.RefreshOperations(session.ID, TranscriptOperations(messages)); err != nil {
				return err
			}
			continue
		}
		_, err = s.UpdateCheckpoint(session.ID, func(cp *TaskCheckpoint) { *cp = CheckpointFromTranscript(session, messages) })
		if err != nil {
			return err
		}
	}
	return nil
}

// CheckpointFromTranscript builds a read-only checkpoint from a session and its transcript.
func CheckpointFromTranscript(session storage.Session, messages []storage.Message) TaskCheckpoint {
	cp := TaskCheckpoint{SessionID: session.ID, CurrentProvider: session.ModelProvider, CurrentModel: session.Model}
	if session.RuntimeRef != nil {
		cp.CurrentProvider = session.RuntimeRef.Agent
		cp.GitWorktree = session.RuntimeRef.ProjectPath
		if cp.GitWorktree == "" {
			cp.GitWorktree = session.RuntimeRef.Cwd
		}
	}
	cp.PendingToolOps = TranscriptOperations(messages)
	cp.NextAction = "Inspect the interrupted task and existing results before continuing. Never replay an uncertain operation."
	for _, message := range messages {
		if message.Content == "" {
			continue
		}
		if cp.OriginalObjective == "" && message.Role == "user" {
			cp.OriginalObjective = message.Content
		}
		cp.ConversationMessages = append(cp.ConversationMessages, ConversationMessage{Role: message.Role, Content: message.Content})
	}
	return cp
}
