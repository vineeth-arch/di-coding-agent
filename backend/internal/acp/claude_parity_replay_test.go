package acp

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	acpschema "github.com/gluonfield/acp-transport/acp"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
)

// replayParityToolCalls merges every tool_call/tool_call_update frame in a
// claude-parity fixture, keyed by tool call id.
func replayParityToolCalls(t *testing.T, name string) map[string]*sessionevents.ACPToolCall {
	t.Helper()
	file, err := os.Open(filepath.Join("testdata", "claude-parity", name+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	calls := map[string]*sessionevents.ACPToolCall{}
	scanner := bufio.NewScanner(file)
	scanner.Buffer(nil, 1<<20)
	for scanner.Scan() {
		var frame struct {
			Update json.RawMessage `json:"update"`
		}
		var kind struct {
			SessionUpdate string `json:"sessionUpdate"`
		}
		if json.Unmarshal(scanner.Bytes(), &frame) != nil || json.Unmarshal(frame.Update, &kind) != nil {
			t.Fatal("bad fixture line")
		}
		if kind.SessionUpdate != "tool_call" && kind.SessionUpdate != "tool_call_update" {
			continue
		}
		var update acpschema.ToolCallUpdate
		if err := json.Unmarshal(frame.Update, &update); err != nil {
			t.Fatal(err)
		}
		call := calls[string(update.ToolCallID)]
		if call == nil {
			call = &sessionevents.ACPToolCall{}
			calls[string(update.ToolCallID)] = call
		}
		mergeToolCall(call, toolUpdateSnapshot(update))
	}
	return calls
}

func TestCompactionReplayFillsBoundaryNumbers(t *testing.T) {
	for _, call := range replayParityToolCalls(t, "compact") {
		if call.Compaction == nil {
			continue
		}
		if c := *call.Compaction; c.Trigger != "manual" || c.PreTokens != 32951 || c.PostTokens != 19123 || c.DurationMs != 5533 {
			t.Fatalf("compaction = %+v", c)
		}
		return
	}
	t.Fatal("no compaction tool call")
}

func TestBackgroundBashReplayMarksBackground(t *testing.T) {
	for _, call := range replayParityToolCalls(t, "background-bash") {
		if call.Runtime.Background {
			return
		}
	}
	t.Fatal("no backgrounded tool call")
}
