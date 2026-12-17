package acp

import (
	"context"
	"fmt"
	"slices"
	"testing"

	acpschema "github.com/gluonfield/acp-transport/acp"
	"github.com/gluonfield/acp-transport/jsonrpc"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
	"github.com/gluonfield/jaz/protocol"
)

func replayClaudeSubagentEvents(t *testing.T, name string) map[string]sessionevents.ProviderSubagentEvent {
	t.Helper()
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	session, err := store.CreateSession(storage.CreateSession{Slug: "claude-subagents", Runtime: storage.RuntimeACP})
	if err != nil {
		t.Fatal(err)
	}
	frames := readClaudeFrames(t, name)
	manager := NewManager(store, Config{}, nil)
	manager.Events = sessionevents.New()
	job := &jobState{Job: Job{ID: session.ID, Slug: session.Slug, ACPAgent: AgentClaude, ACPSession: frames[0].SessionID}}
	manager.jobsByID[session.ID] = job
	manager.jobsByACP[frames[0].SessionID] = job
	for _, frame := range frames {
		if _, rpcErr := manager.handleJSONRPC(context.Background(), jsonrpc.Request{
			Method: acpschema.ClientMethodSessionUpdate,
			Params: frame.raw,
		}); rpcErr != nil {
			t.Fatal(rpcErr)
		}
	}
	stored, err := store.LoadSessionEvents(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	merged := make(map[string]sessionevents.ProviderSubagentEvent)
	for _, event := range stored {
		if subagent := event.ProviderSubagent; event.Type == sessionevents.TypeProviderSubagent && subagent != nil {
			merged[subagent.ID] = sessionevents.MergeProviderSubagentEvent(merged[subagent.ID], *subagent)
		}
	}
	return merged
}

func TestClaudeSubagentStepsFromForegroundReplay(t *testing.T) {
	got := replayClaudeSubagentEvents(t, "foreground")["a67d6e6f71a543725"]
	if got.Steps != 1 || !slices.Equal(got.RecentSteps, []string{"Read token.txt"}) {
		t.Fatalf("steps = %d %v", got.Steps, got.RecentSteps)
	}
	if got.Status != sessionevents.SubagentCompleted {
		t.Fatalf("status-only update lost: status = %q", got.Status)
	}
}

func TestClaudeSubagentStepsFromNestedReplay(t *testing.T) {
	merged := replayClaudeSubagentEvents(t, "nested")
	var coordinator sessionevents.ProviderSubagentEvent
	for _, subagent := range merged {
		if subagent.Name == "Coordinator" {
			coordinator = subagent
		}
	}
	if coordinator.Steps != 1 || !slices.Equal(coordinator.RecentSteps, []string{"Inner reader"}) {
		t.Fatalf("coordinator steps = %d %v", coordinator.Steps, coordinator.RecentSteps)
	}
	for _, subagent := range merged {
		if subagent.Name == "Inner reader" && subagent.Steps != 0 {
			t.Fatalf("inner reader steps = %d", subagent.Steps)
		}
	}
}

func claudeToolCall(t *testing.T, job *jobState, id, title, toolName, parent string, rawInput map[string]any) providerSubagentUpdate {
	t.Helper()
	claude := map[string]any{"toolName": toolName}
	if parent != "" {
		claude["parentToolUseId"] = parent
	}
	return job.toolCallSubagent(acpschema.ToolCallID(id), map[string]any{"claudeCode": claude}, title, rawInput)
}

func claudeSubagentRecord(id, prompt string) map[string]any {
	return map[string]any{"jaz": map[string]any{"providerSubagent": map[string]any{"id": id, "prompt": prompt}}}
}

func TestSubagentStepsCapKeepsNewest(t *testing.T) {
	job := &jobState{Job: Job{ACPAgent: AgentClaude}}
	claudeToolCall(t, job, "agent", "Task", "Agent", "", nil)
	job.toolCallSubagent("agent", map[string]any{}, "", map[string]any{"prompt": "do it"})
	job.toolCallSubagent("agent", claudeSubagentRecord("sub", "do it"), "", nil)
	var last providerSubagentUpdate
	total := protocol.MaxSubagentSteps + 7
	for i := 1; i <= total; i++ {
		last = claudeToolCall(t, job, fmt.Sprintf("n%d", i), fmt.Sprintf("step %d", i), "Read", "agent", nil)
		if !last.consume || len(last.subagents) != 1 {
			t.Fatalf("step %d: %#v", i, last)
		}
	}
	got := last.subagents[0]
	if got.ID != "sub" || got.Steps != total || len(got.RecentSteps) != protocol.MaxSubagentSteps ||
		got.RecentSteps[0] != "step 8" || got.RecentSteps[len(got.RecentSteps)-1] != fmt.Sprintf("step %d", total) {
		t.Fatalf("got %d steps, %d recent, first %q", got.Steps, len(got.RecentSteps), got.RecentSteps[0])
	}
	// A repeat report of an already seen call is not a new step.
	if again := claudeToolCall(t, job, "n1", "step 1", "Read", "agent", nil); len(again.subagents) != 0 || !again.consume {
		t.Fatalf("repeat report published %#v", again)
	}
}

func TestSubagentStepsRecordBeforePrompt(t *testing.T) {
	job := &jobState{Job: Job{ACPAgent: AgentClaude}}
	claudeToolCall(t, job, "agent", "Task", "Agent", "", nil)
	job.toolCallSubagent("agent", claudeSubagentRecord("sub", "do it"), "", nil)
	job.toolCallSubagent("agent", map[string]any{}, "", map[string]any{"prompt": "do it"})
	got := claudeToolCall(t, job, "n1", "", "Bash", "agent", nil)
	if len(got.subagents) != 1 || got.subagents[0].ID != "sub" || !slices.Equal(got.subagents[0].RecentSteps, []string{"Bash"}) {
		t.Fatalf("got %#v", got.subagents)
	}
}

func TestSubagentStepsUnmappedParentPublishesNothing(t *testing.T) {
	job := &jobState{Job: Job{ACPAgent: AgentClaude}}
	got := claudeToolCall(t, job, "n1", "Read x", "Read", "unknown-agent", nil)
	if len(got.subagents) != 0 || !got.consume {
		t.Fatalf("got %#v", got)
	}
}

func TestMergeProviderSubagentKeepsSteps(t *testing.T) {
	prev := sessionevents.ProviderSubagentEvent{ID: "sub", Steps: 2, RecentSteps: []string{"a", "b"}}
	next := sessionevents.ProviderSubagentEvent{ID: "sub", Status: sessionevents.SubagentCompleted}
	got := sessionevents.MergeProviderSubagentEvent(prev, next)
	if got.Steps != 2 || !slices.Equal(got.RecentSteps, []string{"a", "b"}) || got.Status != sessionevents.SubagentCompleted {
		t.Fatalf("got %#v", got)
	}
	next.Steps, next.RecentSteps = 3, []string{"a", "b", "c"}
	if got := sessionevents.MergeProviderSubagentEvent(prev, next); got.Steps != 3 || len(got.RecentSteps) != 3 {
		t.Fatalf("got %#v", got)
	}
}

func TestSubagentTodoWriteBecomesItsPlan(t *testing.T) {
	job := &jobState{Job: Job{ACPAgent: AgentClaude}}
	claudeToolCall(t, job, "agent", "Task", "Agent", "", nil)
	job.toolCallSubagent("agent", map[string]any{}, "", map[string]any{"prompt": "do it"})
	job.toolCallSubagent("agent", claudeSubagentRecord("sub", "do it"), "", nil)
	todos := func(second string) map[string]any {
		return map[string]any{"todos": []any{
			map[string]any{"content": "Read files", "status": "completed"},
			map[string]any{"content": "Write fix", "status": second},
		}}
	}
	planOf := func(u providerSubagentUpdate) []protocol.PlanEntry {
		for _, s := range u.subagents {
			if s.ID == "sub" && len(s.Plan) > 0 {
				return s.Plan
			}
		}
		return nil
	}
	first := claudeToolCall(t, job, "todo1", "Update todos", "TodoWrite", "agent", todos("in_progress"))
	if p := planOf(first); len(p) != 2 || p[1].Status != "in_progress" {
		t.Fatalf("first plan = %#v", first.subagents)
	}
	// A later report of the same call carries only the new input, no parent or tool name.
	later := job.toolCallSubagent("todo1", map[string]any{}, "", todos("completed"))
	if p := planOf(later); len(p) != 2 || p[1].Status != "completed" || !later.consume {
		t.Fatalf("updated plan = %#v", later)
	}
	// Other tools never produce a plan.
	if p := planOf(claudeToolCall(t, job, "r1", "Read", "Read", "agent", todos("pending"))); p != nil {
		t.Fatalf("Read produced plan %#v", p)
	}
}
