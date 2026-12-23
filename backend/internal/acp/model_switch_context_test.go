package acp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
	"github.com/gluonfield/jaz/protocol"
)

func TestModelSwitchContextCarriesRepliesAndToolResultsButNotThePostSwitchPrompt(t *testing.T) {
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	session, err := store.CreateSession(storage.CreateSession{Slug: "handover", Runtime: storage.RuntimeACP, RuntimeRef: &storage.RuntimeRef{Type: storage.RuntimeACP, Agent: AgentCodex}})
	if err != nil {
		t.Fatal(err)
	}
	pause := func() { time.Sleep(5 * time.Millisecond) }
	if err := storage.AppendUserMessage(store, session.ID, "where is the config", nil, nil, false); err != nil {
		t.Fatal(err)
	}
	pause()
	acpEvent := func(run string) *sessionevents.ACPEvent {
		return &sessionevents.ACPEvent{ID: session.ID, TextRunID: run}
	}
	if err := store.AppendSessionEvents(session.ID,
		sessionevents.Event{Type: sessionevents.TypeACPMessage, Content: "It lives in ", ACP: acpEvent("m1"), At: time.Now()},
		sessionevents.Event{Type: sessionevents.TypeACPMessage, Content: "config.yaml.", ACP: acpEvent("m1"), At: time.Now()},
		sessionevents.Event{Type: "acp_tool", ACP: &sessionevents.ACPEvent{ID: session.ID, ToolCalls: []sessionevents.ACPToolCall{{
			ID: "t1", ToolName: "read_file", Content: []sessionevents.ACPToolContent{{Type: "text", Text: "port: 8080 token=sk-abcdefghijklmnopqrstuvwxyz123456"}},
		}}}, At: time.Now()},
	); err != nil {
		t.Fatal(err)
	}
	pause()
	if _, err := store.SwitchSessionAgent(context.Background(), session.ID, storage.AgentSelection{Agent: AgentClaude, PreserveContext: true}); err != nil {
		t.Fatal(err)
	}
	pause()
	if err := storage.AppendUserMessage(store, session.ID, "post-switch prompt", nil, nil, false); err != nil {
		t.Fatal(err)
	}
	overview, err := store.LoadSessionOverviewEvents(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := NewManager(store, Config{}, nil).modelSwitchContext(session.ID, overview)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"[user] where is the config", "[assistant] It lives in config.yaml.", "[tool read_file] port: 8080"} {
		if !strings.Contains(got, want) {
			t.Errorf("handover is missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "post-switch prompt") || strings.Contains(got, "sk-abcdefghijklmnopqrstuvwxyz123456") {
		t.Errorf("handover has the post-switch prompt or an unredacted secret:\n%s", got)
	}
}

func TestEventContextEntriesKeepOneEntryPerMessageAndToolCall(t *testing.T) {
	long := strings.Repeat("x", switchToolResultRunes+500)
	events := []sessionevents.Event{
		{SessionID: "s", Type: sessionevents.TypeACPMessage, Content: "a", ACP: &protocol.ACPEvent{ID: "s", TextRunID: "1"}},
		{SessionID: "s", Type: sessionevents.TypeACPMessage, Content: "b", ACP: &protocol.ACPEvent{ID: "s", TextRunID: "1"}},
		{SessionID: "s", Type: sessionevents.TypeACPMessage, Content: "c", ACP: &protocol.ACPEvent{ID: "s", TextRunID: "2"}},
		{SessionID: "s", Type: "acp_tool", ACP: &protocol.ACPEvent{ID: "s", ToolCalls: []protocol.ACPToolCall{{ID: "t", ToolName: "bash", Content: []protocol.ACPToolContent{{Text: "running"}}}}}},
		{SessionID: "s", Type: "acp_tool", ACP: &protocol.ACPEvent{ID: "s", ToolCalls: []protocol.ACPToolCall{{ID: "t", ToolName: "bash", Content: []protocol.ACPToolContent{{Text: long}}}}}},
	}
	entries := eventContextEntries("s", events)
	if len(entries) != 3 || entries[0].text != "[assistant] ab" || entries[1].text != "[assistant] c" {
		t.Fatalf("entries = %+v", entries)
	}
	if runes := len([]rune(entries[2].text)); runes > len("[tool bash] ")+switchToolResultRunes+3 {
		t.Fatalf("tool result not truncated: %d runes", runes)
	}
}
