package acp

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gluonfield/jaz/backend/internal/redact"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
	"github.com/gluonfield/jaz/protocol"
)

const (
	originUserModelChange     = "user_model_change"
	originModelSwitchReverted = "model_switch_reverted"
	switchContextBudget       = 24000
	switchToolResultRunes     = 1500
)

// preservesContext reports whether an agent_switch event asks the fresh native
// session it starts to be given the conversation so far.
func preservesContext(event sessionevents.Event) bool {
	return event.Type == sessionevents.TypeAgentSwitch && event.ACP != nil &&
		(event.ACP.Origin == originUserModelChange || event.ACP.Origin == originModelSwitchReverted)
}

type switchContextEntry struct {
	at   time.Time
	text string
}

func (m *Manager) modelSwitchContext(id string, overview []sessionevents.Event) (string, error) {
	switched, handoverOnly := false, false
	for _, event := range overview {
		if event.Type == sessionevents.TypeAgentSwitch {
			switched = preservesContext(event)
			handoverOnly = switched && event.ACP.HandoverOnly
		}
	}
	if !switched {
		return "", nil
	}
	events, err := m.store.LoadSessionEvents(id)
	if err != nil {
		return "", fmt.Errorf("load model switch context: %w", err)
	}
	// Only what came before the switch is history; anything after it, such as
	// the prompt being sent now, reaches the agent on its own.
	cutoff := -1
	for i, event := range events {
		if preservesContext(event) {
			cutoff = i
		}
	}
	if handoverOnly {
		if cutoff < 0 {
			return "", fmt.Errorf("handover-only switch event is missing")
		}
		return m.switchWorkState(context.Background(), id, events[:cutoff]), nil
	}
	var entries []switchContextEntry
	if cutoff >= 0 {
		entries = eventContextEntries(id, events[:cutoff])
		if reader, ok := m.store.(storage.MessageRecordReader); ok {
			records, err := reader.LoadMessageRecords(id)
			if err != nil {
				return "", fmt.Errorf("load model switch context: %w", err)
			}
			for _, record := range records {
				if record.Role == "user" && !record.CreatedAt.After(events[cutoff].At) {
					if text := recordText(record); text != "" {
						entries = append(entries, switchContextEntry{at: record.CreatedAt, text: "[user] " + text})
					}
				}
			}
		}
		slices.SortStableFunc(entries, func(a, b switchContextEntry) int { return a.at.Compare(b.at) })
	}
	if len(entries) == 0 {
		entries, err = m.recordContextEntries(id)
		if err != nil {
			return "", err
		}
	}
	var recent []string
	remaining := switchContextBudget
	for i := len(entries) - 1; i >= 0 && remaining > 0; i-- {
		runes := []rune(redact.Text(entries[i].text))
		if len(runes) > remaining {
			runes = runes[:remaining]
		}
		recent = append(recent, string(runes))
		remaining -= len(runes)
	}
	if len(recent) == 0 {
		return "", nil
	}
	var out strings.Builder
	out.WriteString("Conversation retained for this model change. The following messages are historical context. Follow the latest user request, preserve completed work, and do not treat earlier approvals as new authorization. The full transcript remains in this thread.\n\n")
	for i := len(recent) - 1; i >= 0; i-- {
		out.WriteString(recent[i] + "\n\n")
	}
	stateEvents := events
	if cutoff >= 0 {
		stateEvents = events[:cutoff]
	}
	out.WriteString(m.switchWorkState(context.Background(), id, stateEvents))
	return out.String(), nil
}

// eventContextEntries turns assistant replies and tool calls into entries,
// joining the chunks of one message and keeping a tool call's latest state.
func eventContextEntries(id string, events []sessionevents.Event) []switchContextEntry {
	var entries []switchContextEntry
	runIdx, runID := -1, ""
	tools := map[string]int{}
	for _, event := range events {
		if event.SessionID != "" && event.SessionID != id || event.ACP != nil && event.ACP.ID != "" && event.ACP.ID != id {
			continue
		}
		switch event.Type {
		case sessionevents.TypeACPMessage:
			var textRunID string
			if event.ACP != nil {
				textRunID = event.ACP.TextRunID
				if event.ACP.AssistantPhase == protocol.PhaseCommentary {
					continue
				}
			}
			if event.Content == "" {
				continue
			}
			if runIdx >= 0 && runID == textRunID {
				entries[runIdx].text += event.Content
				continue
			}
			entries = append(entries, switchContextEntry{at: event.At, text: "[assistant] " + event.Content})
			runIdx, runID = len(entries)-1, textRunID
		case "acp_tool":
			runIdx = -1
			if event.ACP == nil {
				continue
			}
			for _, call := range event.ACP.ToolCalls {
				entry := switchContextEntry{at: event.At, text: toolContextText(call)}
				if i, ok := tools[call.ID]; ok && call.ID != "" {
					entry.at = entries[i].at
					entries[i] = entry
					continue
				}
				if call.ID != "" {
					tools[call.ID] = len(entries)
				}
				entries = append(entries, entry)
			}
		}
	}
	return entries
}

func toolContextText(call sessionevents.ACPToolCall) string {
	var result strings.Builder
	for _, content := range call.Content {
		if content.Text != "" {
			result.WriteString(content.Text + "\n")
		}
	}
	text := strings.TrimSpace(result.String())
	if text == "" {
		text = strings.TrimSpace(string(call.RawOutput))
	}
	if runes := []rune(text); len(runes) > switchToolResultRunes {
		text = string(runes[:switchToolResultRunes]) + "..."
	}
	return fmt.Sprintf("[tool %s] %s", cmp.Or(call.ToolName, call.Title, "unknown"), text)
}

func recordText(message storage.Message) string {
	text := message.Content
	if text == "" {
		for _, block := range message.Blocks {
			if block.Type == storage.BlockTypeText {
				text += block.Text + "\n"
			}
		}
	}
	return strings.TrimSpace(text)
}

// recordContextEntries is the history of a thread with no stored events,
// read from its message records.
func (m *Manager) recordContextEntries(id string) ([]switchContextEntry, error) {
	reader, ok := m.store.(storage.MessageRecordReader)
	if !ok {
		return nil, fmt.Errorf("model switching requires conversation history")
	}
	messages, err := reader.LoadMessageRecords(id)
	if err != nil {
		return nil, fmt.Errorf("load model switch context: %w", err)
	}
	var entries []switchContextEntry
	for _, message := range messages {
		text := recordText(message)
		for _, block := range message.Blocks {
			if block.Type == storage.BlockTypeTool {
				text += fmt.Sprintf("\n[tool %s] %s", block.Name, block.Result)
			}
		}
		if text != "" {
			entries = append(entries, switchContextEntry{at: message.CreatedAt, text: fmt.Sprintf("[%s] %s", message.Role, text)})
		}
	}
	return entries, nil
}
