package app

import (
	"context"
	"strings"

	"github.com/gluonfield/jaz/backend/internal/failover"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

type autoFailoverHook struct {
	store    storage.Store
	failover *failover.Service
}

func newAutoFailoverHook(store storage.Store, fo *failover.Service) *autoFailoverHook {
	if store == nil || fo == nil {
		return nil
	}
	return &autoFailoverHook{store: store, failover: fo}
}

func (h *autoFailoverHook) ShouldAttempt(session storage.Session, errText string) bool {
	if h == nil || h.failover == nil {
		return false
	}
	if session.ParentID != "" || session.SourceType != "" {
		return false
	}
	if session.Turn != nil && session.Turn.NextAgent != nil {
		return false
	}
	policy := h.failover.Policy()
	if policy.Stopped || policy.Mode == failover.ModeManual {
		return false
	}
	return failover.ClassifyFailure(errText, 0, "").EligibleFallback
}

func (h *autoFailoverHook) TryAutoFailover(ctx context.Context, session storage.Session, errText string) (string, string, bool) {
	if !h.ShouldAttempt(session, errText) {
		return "", "", false
	}
	cp, err := h.failover.LoadCheckpoint(session.ID)
	if err != nil {
		cp = failover.TaskCheckpoint{SessionID: session.ID}
	}
	cp.SessionID = session.ID
	current := ""
	projectDir := ""
	if session.RuntimeRef != nil {
		current = session.RuntimeRef.Agent
		projectDir = firstNonEmptyString(session.RuntimeRef.ProjectPath, session.RuntimeRef.Cwd)
	}
	cp.CurrentProvider = strings.ToLower(strings.TrimSpace(firstNonEmptyString(current, session.ModelProvider, cp.CurrentProvider)))
	if session.Model != "" {
		cp.CurrentModel = session.Model
	}
	if reader, ok := h.store.(storage.MessageRecordReader); ok {
		if msgs, err := reader.LoadMessageRecords(session.ID); err == nil && len(msgs) > 0 {
			conv := make([]failover.ConversationMessage, 0, len(msgs))
			for _, m := range msgs {
				text := strings.TrimSpace(m.Content)
				if text == "" {
					for _, b := range m.Blocks {
						if b.Type == storage.BlockTypeText && strings.TrimSpace(b.Text) != "" {
							if text != "" {
								text += "\n"
							}
							text += strings.TrimSpace(b.Text)
						}
					}
				}
				if text == "" {
					continue
				}
				if cp.OriginalObjective == "" && m.Role == "user" {
					cp.OriginalObjective = text
				}
				conv = append(conv, failover.ConversationMessage{
					Role:      m.Role,
					Content:   text,
					Provider:  cp.CurrentProvider,
					Timestamp: m.CreatedAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
				})
			}
			cp.ConversationMessages = conv
		}
	}
	if strings.TrimSpace(errText) != "" {
		cp.Errors = append(cp.Errors, strings.TrimSpace(errText))
		if len(cp.Errors) > 5 {
			cp.Errors = cp.Errors[len(cp.Errors)-5:]
		}
	}
	cp.NextAction = "Continue the active task cleanly from where " + cp.CurrentProvider + " stopped after: " + strings.TrimSpace(errText)

	res, err := h.failover.ExecuteHandoff(ctx, failover.HandoffRequest{
		SessionID:    session.ID,
		ProjectDir:   projectDir,
		TriggerError: errText,
		Checkpoint:   cp,
	})
	if err != nil || !res.OK || res.SuggestedOnly || res.PausedForReconcile || strings.TrimSpace(res.BoundedContextPrompt) == "" {
		return "", "", false
	}
	return res.BoundedContextPrompt, res.SelectedProvider, true
}

func firstNonEmptyString(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
