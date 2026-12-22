package acp

import (
	"fmt"
	"strings"

	"github.com/gluonfield/jaz/backend/internal/redact"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

func (m *Manager) modelSwitchContext(id string, overview []sessionevents.Event) (string, error) {
	switched := false
	for _, event := range overview {
		if event.Type == sessionevents.TypeAgentSwitch {
			switched = event.ACP != nil && event.ACP.Origin == "user_model_change"
		}
	}
	if !switched {
		return "", nil
	}
	reader, ok := m.store.(storage.MessageRecordReader)
	if !ok {
		return "", fmt.Errorf("model switching requires conversation history")
	}
	messages, err := reader.LoadMessageRecords(id)
	if err != nil {
		return "", fmt.Errorf("load model switch context: %w", err)
	}
	const budget = 24000
	var recent []string
	remaining := budget
	for i := len(messages) - 1; i >= 0 && len(recent) < 20 && remaining > 0; i-- {
		message := messages[i]
		text := message.Content
		if text == "" {
			for _, block := range message.Blocks {
				if block.Type == storage.BlockTypeText {
					text += block.Text + "\n"
				}
			}
		}
		for _, block := range message.Blocks {
			if block.Type == storage.BlockTypeTool {
				text += fmt.Sprintf("\n[tool %s] %s", block.Name, block.Result)
			}
		}
		if text == "" {
			continue
		}
		text = redact.Text(text)
		runes := []rune(text)
		if len(runes) > remaining {
			runes = runes[:remaining]
		}
		recent = append(recent, fmt.Sprintf("[%s] %s", message.Role, string(runes)))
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
	return out.String(), nil
}
