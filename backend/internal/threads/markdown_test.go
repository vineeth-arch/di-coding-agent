package threads

import (
	"strings"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

func TestTranscriptMarkdown(t *testing.T) {
	session := storage.Session{Title: "Demo", Model: "m", ReasoningEffort: "high", RuntimeRef: &storage.RuntimeRef{Agent: "claude", Cwd: "/w"}, CreatedAt: time.Now()}
	records := []storage.Message{
		{Role: "user", Content: "key sk-ant-abcdefghijklmnop here"},
		{Role: "assistant", Content: "done", Blocks: []storage.Block{{Type: storage.BlockTypeTool, Name: "Bash", InputJSON: `{"c":"ls"}`, Result: "out\n```\ninner\n```"}, {Type: storage.BlockTypeTool, Name: "Bash", InputJSON: strings.Repeat("a", 5000)}}},
	}
	md := TranscriptMarkdown(session, records, nil, true)
	for _, want := range []string{"# Demo", "- Agent: claude", "## User", "## Assistant", "Tool: Bash", "…", "````\nout", "| Bash | 2 |", "Exported while a turn was in progress"} {
		if !strings.Contains(md, want) {
			t.Errorf("missing %q in:\n%s", want, md)
		}
	}
	if strings.Contains(md, "sk-ant-abcdefghijklmnop") {
		t.Error("secret not redacted")
	}
	if !strings.HasPrefix(TranscriptMarkdown(storage.Session{}, nil, nil, false), "# Untitled thread") {
		t.Error("untitled header")
	}
}
