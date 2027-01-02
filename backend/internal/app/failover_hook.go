package app

import (
	"context"
	"errors"
	"strings"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/failover"
	"github.com/gluonfield/jaz/backend/internal/quota"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

type autoFailoverHook struct {
	store    storage.Store
	failover *failover.Service
	quota    limitSource
}

// limitSource is the cached plan-limit alert for a thread's agent.
type limitSource interface {
	CachedAlert(agent, modelProvider string) quota.AlertLevel
}

func newAutoFailoverHook(store storage.Store, fo *failover.Service, limits limitSource) *autoFailoverHook {
	if store == nil || fo == nil {
		return nil
	}
	return &autoFailoverHook{store: store, failover: fo, quota: limits}
}

// LimitApproaching returns a handoff trigger when proactive handoff is on and
// the thread's provider is at the handoff level or worse; empty otherwise.
func (h *autoFailoverHook) LimitApproaching(session storage.Session) string {
	if !h.eligible(session) || h.quota == nil || !h.failover.Policy().ProactiveHandoff || session.RuntimeRef == nil {
		return ""
	}
	agent := session.RuntimeRef.Agent
	switch h.quota.CachedAlert(agent, session.ModelProvider) {
	case quota.AlertHandoff, quota.AlertExhausted:
		return "Plan limit approaching: " + agent + " session limit is at the handoff level, so this thread switches provider before it runs out."
	}
	return ""
}

// eligible reports whether the policy lets this thread switch provider on its own.
func (h *autoFailoverHook) eligible(session storage.Session) bool {
	if h == nil || h.failover == nil {
		return false
	}
	if session.ParentID != "" || session.SourceType != "" {
		return false
	}
	if session.PendingAgent != nil {
		return false
	}
	policy := h.failover.Policy()
	return !policy.Stopped && policy.Mode != failover.ModeManual
}

// ShouldAttempt reports whether a finished turn hit a provider limit: a failed
// turn's error, or the short limit notice a turn that ended normally replied with.
func (h *autoFailoverHook) ShouldAttempt(session storage.Session, text string, failed bool) bool {
	if !h.eligible(session) {
		return false
	}
	if failed {
		return failover.ClassifyFailure(text, 0, "").EligibleFallback
	}
	return failover.IsLimitMessage(text)
}

func (h *autoFailoverHook) LimitWaits() *failover.Service { return h.failover }

// MayWait reports whether the thread may continue without the person once its
// limit resets.
func (h *autoFailoverHook) MayWait(session storage.Session) bool {
	if !h.eligible(session) {
		return false
	}
	policy := h.failover.Policy()
	if policy.Mode == failover.ModeSuggestFallback || !policy.ResumeAfterReset {
		return false
	}
	cp, err := h.failover.LoadCheckpoint(session.ID)
	if err != nil && !errors.Is(err, storage.ErrSettingNotFound) {
		return false
	}
	if reader, ok := h.store.(storage.MessageRecordReader); ok {
		messages, err := reader.LoadMessageRecords(session.ID)
		if err != nil {
			return false
		}
		cp.PendingToolOps = failover.MergeOperations(failover.TranscriptOperations(messages), cp.PendingToolOps)
	}
	return failover.ReconcileReason(cp) == ""
}

func (h *autoFailoverHook) TurnSucceeded(sessionID string) {
	if h != nil && h.failover != nil {
		h.failover.ResetHandoffs(sessionID)
	}
}

func (h *autoFailoverHook) TryAutoFailover(ctx context.Context, session storage.Session, errText string, failed bool) (string, string, string, bool) {
	if !h.eligible(session) {
		return "", "", "", false
	}
	cp, projectDir := h.checkpoint(session, errText)
	res, err := h.failover.ExecuteHandoff(ctx, failover.HandoffRequest{
		SessionID:    session.ID,
		ProjectDir:   projectDir,
		TriggerError: errText,
		Checkpoint:   cp,
		TurnEnded:    true,
	})
	if err != nil {
		return "", "", "Automatic provider switch failed: " + err.Error(), false
	}
	if res.PausedForReconcile {
		return "", "", "Automatic provider switch paused: " + res.ReconcileReason + " Check it, then continue or switch model from the thread.", false
	}
	if res.OK && res.SuggestedOnly {
		return "", "", "Suggested fallback: " + strings.TrimSpace(res.SelectedProvider+" "+res.SelectedModel) + ". Switch the thread's model to continue there.", false
	}
	if !res.OK || strings.TrimSpace(res.BoundedContextPrompt) == "" {
		return "", "", "", false
	}
	return res.BoundedContextPrompt, res.SelectedProvider, "", true
}

// Handover moves the thread to the agent the user picked and returns the
// bounded context the new agent continues from.
func (h *autoFailoverHook) Handover(ctx context.Context, session storage.Session, choice acp.SpawnRequest) (string, error) {
	if h == nil || h.failover == nil {
		return "", errors.New("agent handover is unavailable")
	}
	cp, projectDir := h.checkpoint(session, "")
	res, err := h.failover.ExecuteHandoff(ctx, failover.HandoffRequest{
		SessionID:           session.ID,
		ProjectDir:          projectDir,
		TargetProvider:      choice.ACPAgent,
		TargetModel:         choice.Model,
		TargetModelProvider: choice.ModelProvider,
		TargetEffort:        choice.ReasoningEffort,
		Checkpoint:          cp,
		ManualOverride:      true,
	})
	if err != nil {
		return "", err
	}
	if !res.OK {
		return "", errors.New(firstNonEmptyString(res.ReconcileReason, res.AllExhaustedAdvice, "could not switch to "+choice.ACPAgent))
	}
	return res.BoundedContextPrompt, nil
}

func (h *autoFailoverHook) checkpoint(session storage.Session, errText string) (failover.TaskCheckpoint, string) {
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
			cp.PendingToolOps = failover.TranscriptOperations(msgs)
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
	errText = strings.TrimSpace(errText)
	if errText == "" {
		cp.NextAction = "Continue the conversation where " + cp.CurrentProvider + " left off."
		return cp, projectDir
	}
	cp.Errors = append(cp.Errors, errText)
	if len(cp.Errors) > 5 {
		cp.Errors = cp.Errors[len(cp.Errors)-5:]
	}
	cp.NextAction = "Continue the active task cleanly from where " + cp.CurrentProvider + " stopped after: " + errText
	return cp, projectDir
}

func firstNonEmptyString(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
