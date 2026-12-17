package threads

import (
	"strings"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
	"github.com/gluonfield/jaz/protocol"
)

// ACP threads keep tool calls only in events, repeated across snapshots.
func TestActivityAndMarkdownUseEventToolCalls(t *testing.T) {
	t0 := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	snap := func(seq int64, status string) sessionevents.Event {
		return sessionevents.Event{Seq: seq, At: t0.Add(time.Duration(seq) * time.Second), ACP: &sessionevents.ACPEvent{ToolCalls: []sessionevents.ACPToolCall{
			{ID: "t1", ToolName: "Bash", Status: status, RawInput: map[string]any{"command": "git status"}, StartedAt: t0.Add(time.Second)},
			{ID: "t2", MCP: &protocol.MCPInvocation{ServerID: "plugin_figma_figma", Tool: "get_screenshot"}, Status: "completed", StartedAt: t0.Add(2 * time.Second)},
		}}}
	}
	plan := "# Ship it\n\n- [x] a\n- [ ] b"
	events := []sessionevents.Event{
		snap(1, "in_progress"), snap(2, "failed"),
		{Seq: 3, At: t0.Add(3 * time.Second), Permission: &sessionevents.ACPPermission{ID: "p1", Content: plan}},
		{Seq: 4, At: t0.Add(4 * time.Second), ACP: &sessionevents.ACPEvent{Permissions: []sessionevents.ACPPermission{{ID: "p2", Content: plan}}}},
	}
	records := []storage.Message{
		{Role: "user", Content: "check repo", CreatedAt: t0},
		{Role: "assistant", Content: "done", CreatedAt: t0.Add(10 * time.Second)},
	}
	a := BuildActivity(records, events)
	if len(a.Tools) != 2 {
		t.Fatalf("tools = %+v, want Bash and figma once each", a.Tools)
	}
	for _, u := range a.Tools {
		if u.Count != 1 {
			t.Errorf("%s counted %d times, want 1 (snapshots must dedupe)", u.Name, u.Count)
		}
		if u.Name == "Bash" && u.Failed != 1 {
			t.Errorf("Bash failed = %d, want 1", u.Failed)
		}
	}
	if len(a.Plugins) != 1 || a.Plugins[0].Name != "figma" {
		t.Errorf("plugins = %+v, want figma", a.Plugins)
	}
	if len(a.Plans) != 1 || a.Plans[0].Title != "Ship it" || a.Plans[0].Done != 1 || a.Plans[0].Total != 2 {
		t.Errorf("plans = %+v, want one deduped approval plan", a.Plans)
	}
	md := TranscriptMarkdown(storage.Session{Title: "T"}, records, events, false)
	bash, user, assistant := strings.Index(md, "Tool: Bash (failed)"), strings.Index(md, "## User"), strings.Index(md, "## Assistant")
	if bash < 0 || !(user < bash && bash < assistant) {
		t.Errorf("event tool call missing or out of order:\n%s", md)
	}
	if strings.Count(md, "Tool: Bash") != 1 || !strings.Contains(md, "git status") {
		t.Errorf("tool call should render once with its input:\n%s", md)
	}
}

// Review fixes: ACP reads without a tool name, verb titles vs connectors, duplicate plans.
func TestActivityACPReadsTitlesAndPlanDedupe(t *testing.T) {
	t0 := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	todos := []any{map[string]any{"content": "Fix causes", "status": "pending"}}
	ev := sessionevents.Event{Seq: 1, At: t0, ACP: &sessionevents.ACPEvent{
		ToolCalls: []sessionevents.ACPToolCall{
			{ID: "r1", Kind: "read", Title: "Read src/main.go", Locations: []protocol.ACPToolLocation{{Path: "/repo/src/main.go"}}, Status: "completed", StartedAt: t0},
			{ID: "e1", Title: "Edit: main.go", Status: "completed", StartedAt: t0},
			{ID: "m1", Title: "github: list_issues", Status: "completed", StartedAt: t0},
			{ID: "p1", ToolName: "TodoWrite", RawInput: map[string]any{"todos": todos}, Status: "completed", StartedAt: t0},
		},
		Plan: []sessionevents.PlanEntry{{Content: "Fix causes", Status: "pending"}},
	}}
	a := BuildActivity(nil, []sessionevents.Event{ev})
	if len(a.FilesRead) != 1 || a.FilesRead[0].Path != "/repo/src/main.go" {
		t.Fatalf("files_read = %+v", a.FilesRead)
	}
	var plugins []string
	for _, p := range a.Plugins {
		plugins = append(plugins, p.Name)
	}
	if strings.Join(plugins, ",") != "github" {
		t.Fatalf("plugins = %v, want only github", plugins)
	}
	if len(a.Plans) != 1 {
		t.Fatalf("plans = %+v, want one deduped plan", a.Plans)
	}
}
