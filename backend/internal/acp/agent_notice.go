package acp

import (
	"strings"

	acpschema "github.com/gluonfield/acp-transport/acp"
	"github.com/gluonfield/jaz/backend/internal/codexcompat"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
)

const codexWarningPrefix = "Warning: "

// agentNotice returns a warning the agent reports beside its answer: a session
// notice (configuration, deprecation, model fallback), or the "Warning: "
// chunk Codex sends without a message id. Its answers always carry one.
// Notices are kept out of the assistant text so a reply, a handover or a bot
// message never contains them.
func agentNotice(agent string, update acpschema.DecodedSessionUpdate, warning *sessionFailure) (string, bool) {
	if warning != nil && warning.notice() {
		return strings.TrimSpace(warning.message()), true
	}
	message, ok := update.(acpschema.AgentMessageChunkUpdate)
	if !ok || message.MessageID != nil || CanonicalAgentName(agent) != AgentCodex {
		return "", false
	}
	text := contentText(message.Content)
	if !strings.HasPrefix(text, codexWarningPrefix) {
		return "", false
	}
	return strings.TrimSpace(strings.TrimPrefix(text, codexWarningPrefix)), true
}

// publishAgentNotice records a notice in order with the turn's output, as its
// own event the transcript shows apart from the answer.
func (m *Manager) publishAgentNotice(job *jobState, text string) {
	if text == "" || codexcompat.IsHiddenWarning(text) {
		return
	}
	view := job.eventView()
	events := make([]sessionevents.Event, 0, 2)
	for _, id := range surfaceSessionIDs(view) {
		events = append(events, sessionevents.Event{SessionID: id, Type: sessionevents.TypeAgentNotice, Content: text})
	}
	_ = m.publishOrderedACPEvents(view, events...)
}
