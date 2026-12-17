package threads

import (
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

// toolUse is one tool call, whichever store holds it. Native threads keep
// calls as message blocks; ACP agent threads keep them only in session events,
// where every snapshot repeats the call, so calls are deduplicated by ID.
type toolUse struct {
	block  storage.Block
	at     time.Time
	failed bool
}

func collectToolUses(records []storage.Message, events []sessionevents.Event) []toolUse {
	var uses []toolUse
	seen := map[string]int{}
	add := func(u toolUse) {
		if u.block.ID != "" {
			if i, ok := seen[u.block.ID]; ok {
				uses[i] = u // later snapshot has the final status and result
				return
			}
			seen[u.block.ID] = len(uses)
		}
		uses = append(uses, u)
	}
	for _, rec := range records {
		for _, b := range rec.Blocks {
			if b.Type == storage.BlockTypeTool {
				add(toolUse{block: b, at: rec.CreatedAt})
			}
		}
	}
	for _, e := range events {
		if e.ACP == nil {
			continue
		}
		for _, tc := range e.ACP.ToolCalls {
			add(eventToolUse(tc, e.At))
		}
	}
	sort.SliceStable(uses, func(i, j int) bool { return uses[i].at.Before(uses[j].at) })
	return uses
}

func eventToolUse(tc sessionevents.ACPToolCall, eventAt time.Time) toolUse {
	name := tc.ToolName
	if name == "" && tc.MCP != nil && tc.MCP.ServerID != "" {
		name = "mcp__" + tc.MCP.ServerID + "__" + tc.MCP.Tool
	}
	input := ""
	if len(tc.RawInput) > 0 {
		if raw, err := json.Marshal(tc.RawInput); err == nil {
			input = string(raw)
		}
	}
	if name == "" && tc.Kind == "execute" {
		// Codex titles shell calls with the command itself; group them as one tool.
		name = "Shell"
		if input == "" {
			input = tc.Title
		}
	}
	if name == "" && tc.Kind == "read" {
		// ACP reads often carry only a title ("Read src/x.go") and a location.
		name = "Read"
		if len(tc.Locations) > 0 && tc.Locations[0].Path != "" && !strings.Contains(input, `"file_path"`) && !strings.Contains(input, `"path"`) {
			if raw, err := json.Marshal(map[string]string{"file_path": tc.Locations[0].Path}); err == nil {
				input = string(raw)
			}
		}
	}
	if name == "" {
		name = tc.Title
	}
	var result []string
	for _, c := range tc.Content {
		if text := strings.TrimSpace(firstNonEmpty(c.Text, c.NewText, c.URI)); text != "" {
			result = append(result, text)
		}
	}
	if len(result) == 0 && tc.Runtime.TerminalOutput != "" {
		result = append(result, tc.Runtime.TerminalOutput)
	}
	if len(result) == 0 && len(tc.RawOutput) > 0 && string(tc.RawOutput) != "null" {
		result = append(result, string(tc.RawOutput))
	}
	at := tc.StartedAt
	if at.IsZero() {
		at = eventAt
	}
	return toolUse{
		block:  storage.Block{Type: storage.BlockTypeTool, ID: tc.ID, Name: name, InputJSON: input, Result: strings.Join(result, "\n")},
		at:     at,
		failed: tc.Status == "failed",
	}
}
