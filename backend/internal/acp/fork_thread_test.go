package acp_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

func forkFixture(t *testing.T, agent string) (*acp.Manager, *sqlitestore.Store, storage.Session, string) {
	t.Helper()
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	forkLog := filepath.Join(t.TempDir(), "fork.log")
	t.Cleanup(func() { store.Close() })
	manager := newFakeNamedAgentManagerWithOptions(t, store, t.TempDir(), agent,
		map[string]string{"JAZ_FAKE_ACP_FORK": "1", "JAZ_FAKE_ACP_FORK_LOG": forkLog}, "", "")
	t.Cleanup(manager.Close)
	cwd := t.TempDir()
	session, err := store.CreateSession(storage.CreateSession{
		Slug: "fork-src", Title: "Source", Runtime: storage.RuntimeACP, Model: "m",
		RuntimeRef: &storage.RuntimeRef{Type: storage.RuntimeACP, Agent: agent, SessionID: "orig-session", Cwd: cwd},
	})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Hour)
	user := func(id, text string, offset time.Duration) storage.Message {
		return storage.Message{Role: "user", Content: text, FromUser: true, CreatedAt: at.Add(offset),
			Blocks: storage.AppendClientRequest(nil, id)}
	}
	if err := store.AppendMessageRecords(session.ID, user("c1", "first", 0), user("c2", "second", 10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	reply := func(id, text string, offset time.Duration) sessionevents.Event {
		return sessionevents.Event{SessionID: session.ID, Type: sessionevents.TypeACPMessage, Content: text, At: at.Add(offset),
			ACP: &sessionevents.ACPEvent{ID: session.ID, TextRunID: "message:" + id}}
	}
	if err := store.AppendSessionEvents(session.ID, reply("A1", "answer one", time.Minute), reply("A2", "answer two", 11*time.Minute)); err != nil {
		t.Fatal(err)
	}
	return manager, store, session, forkLog
}

func TestForkThreadForksAfterThePrecedingAssistantMessage(t *testing.T) {
	manager, store, source, forkLog := forkFixture(t, acp.AgentClaude)
	id, err := manager.ForkThread(context.Background(), source.ID, "c2")
	if err != nil {
		t.Fatal(err)
	}
	forked, err := store.LoadSession(id)
	if err != nil || forked.RuntimeRef.SessionID != "forked-session" || forked.RuntimeRef.Cwd != source.RuntimeRef.Cwd ||
		forked.RuntimeRef.Agent != acp.AgentClaude || forked.Model != "m" {
		t.Fatalf("forked = %+v, %v", forked, err)
	}
	log, _ := os.ReadFile(forkLog)
	if !strings.Contains(string(log), `"sessionId":"orig-session"`) || !strings.Contains(string(log), `"messageId":"A1"`) {
		t.Fatalf("fork request = %s", log)
	}
	messages, _ := store.LoadMessageRecords(id)
	if len(messages) != 1 || messages[0].Content != "first" {
		t.Fatalf("copied messages = %+v", messages)
	}
	events, _ := store.LoadSessionEvents(id)
	if len(events) != 1 || events[0].Content != "answer one" || events[0].SessionID != id {
		t.Fatalf("copied events = %+v", events)
	}
}

func TestForkThreadAtFirstMessageStartsEmptyThread(t *testing.T) {
	manager, store, source, forkLog := forkFixture(t, acp.AgentClaude)
	id, err := manager.ForkThread(context.Background(), source.ID, "c1")
	if err != nil {
		t.Fatal(err)
	}
	forked, _ := store.LoadSession(id)
	if forked.RuntimeRef.SessionID != "" || forked.RuntimeRef.Cwd != source.RuntimeRef.Cwd {
		t.Fatalf("forked ref = %+v", forked.RuntimeRef)
	}
	if _, err := os.Stat(forkLog); !os.IsNotExist(err) {
		t.Fatal("first-message rewind must not call session/fork")
	}
	if messages, _ := store.LoadMessageRecords(id); len(messages) != 0 {
		t.Fatalf("messages = %+v", messages)
	}
}

func TestForkThreadRefusesAgentsThatCannotFork(t *testing.T) {
	manager, _, source, _ := forkFixture(t, acp.AgentCodex)
	if _, err := manager.ForkThread(context.Background(), source.ID, "c2"); !errors.Is(err, acp.ErrForkUnsupported) {
		t.Fatalf("err = %v", err)
	}
}

type forkEvent struct {
	kind, runID string
	at, turn    time.Duration
}

// forkThreadFixture builds a Claude thread from user messages (client id ->
// offset) and events, all relative to one base time.
func forkThreadFixture(t *testing.T, users map[string]time.Duration, order []string, events []forkEvent) (*acp.Manager, *sqlitestore.Store, storage.Session, string) {
	t.Helper()
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	forkLog := filepath.Join(t.TempDir(), "fork.log")
	manager := newFakeNamedAgentManagerWithOptions(t, store, t.TempDir(), acp.AgentClaude,
		map[string]string{"JAZ_FAKE_ACP_FORK": "1", "JAZ_FAKE_ACP_FORK_LOG": forkLog}, "", "")
	t.Cleanup(manager.Close)
	dirs := []storage.RuntimeDirectory{{Cwd: t.TempDir()}}
	session, err := store.CreateSession(storage.CreateSession{
		Slug: "fork-src", Title: "Source", TitleLocked: true, Runtime: storage.RuntimeACP,
		RuntimeRef: &storage.RuntimeRef{Type: storage.RuntimeACP, Agent: acp.AgentClaude, SessionID: "orig-session", Cwd: t.TempDir(), AdditionalDirectories: dirs},
	})
	if err != nil {
		t.Fatal(err)
	}
	base := time.Now().Add(-time.Hour)
	var records []storage.Message
	for _, id := range order {
		records = append(records, storage.Message{Role: "user", Content: id, FromUser: true, CreatedAt: base.Add(users[id]), Blocks: storage.AppendClientRequest(nil, id)})
	}
	if err := store.AppendMessageRecords(session.ID, records...); err != nil {
		t.Fatal(err)
	}
	var stored []sessionevents.Event
	for _, e := range events {
		event := sessionevents.Event{SessionID: session.ID, Type: e.kind, Content: e.runID, At: base.Add(e.at),
			ACP: &sessionevents.ACPEvent{ID: session.ID}}
		if e.kind == sessionevents.TypeACPMessage && e.runID != "" {
			event.ACP.TextRunID = "message:" + e.runID
		}
		if e.kind == sessionevents.TypeTurnFinished {
			event.ACP.TurnStartedAt = base.Add(e.turn)
		}
		stored = append(stored, event)
	}
	if err := store.AppendSessionEvents(session.ID, stored...); err != nil {
		t.Fatal(err)
	}
	return manager, store, session, forkLog
}

func TestForkThreadRewindsSteeredPromptToItsTurnStart(t *testing.T) {
	s := time.Second
	// Turn 1 starts with c1; the user steers with s1 while it runs; turn 2 is c2.
	users := map[string]time.Duration{"c1": 0, "s1": 2 * s, "c2": 10 * s}
	events := []forkEvent{
		{kind: sessionevents.TypeACPMessage, runID: "A1", at: 1 * s},
		{kind: sessionevents.TypeACPMessage, runID: "A2", at: 3 * s},
		{kind: sessionevents.TypeTurnFinished, at: 4 * s, turn: 0},
		{kind: sessionevents.TypeACPMessage, runID: "A3", at: 12 * s},
		{kind: sessionevents.TypeTurnFinished, at: 14 * s, turn: 10 * s},
	}
	manager, store, source, forkLog := forkThreadFixture(t, users, []string{"c1", "s1", "c2"}, events)

	// Rewinding c2 keeps the whole first turn, including the reply after the steer.
	id, err := manager.ForkThread(context.Background(), source.ID, "c2")
	if err != nil {
		t.Fatal(err)
	}
	if log, _ := os.ReadFile(forkLog); !strings.Contains(string(log), `"messageId":"A2"`) {
		t.Fatalf("fork request = %s", log)
	}
	if messages, _ := store.LoadMessageRecords(id); len(messages) != 2 {
		t.Fatalf("copied %d messages, want c1 and s1", len(messages))
	}

	// Rewinding the steered prompt rewinds to the start of the turn it joined.
	id, err = manager.ForkThread(context.Background(), source.ID, "s1")
	if err != nil {
		t.Fatal(err)
	}
	forked, _ := store.LoadSession(id)
	if messages, _ := store.LoadMessageRecords(id); forked.RuntimeRef.SessionID != "" || len(messages) != 0 {
		t.Fatalf("steered rewind = %+v with %d messages", forked.RuntimeRef, len(messages))
	}
}

func TestForkThreadErrorsWhenEarlierRepliesHaveNoAgentMessageID(t *testing.T) {
	s := time.Second
	manager, _, source, _ := forkThreadFixture(t,
		map[string]time.Duration{"c1": 0, "c2": 10 * s}, []string{"c1", "c2"},
		[]forkEvent{{kind: sessionevents.TypeACPMessage, at: s}, {kind: sessionevents.TypeTurnFinished, at: 2 * s, turn: 0}})
	if _, err := manager.ForkThread(context.Background(), source.ID, "c2"); err == nil {
		t.Fatal("expected an error instead of a session without history")
	}
}

func TestForkThreadUnknownMessageAndCopiedFields(t *testing.T) {
	s := time.Second
	manager, store, source, _ := forkThreadFixture(t,
		map[string]time.Duration{"c1": 0, "c2": 10 * s}, []string{"c1", "c2"},
		[]forkEvent{{kind: sessionevents.TypeACPMessage, runID: "A1", at: s}, {kind: sessionevents.TypeTurnFinished, at: 2 * s, turn: 0}})
	if _, err := manager.ForkThread(context.Background(), source.ID, "nope"); !errors.Is(err, acp.ErrMessageNotFound) {
		t.Fatalf("err = %v", err)
	}
	id, err := manager.ForkThread(context.Background(), source.ID, "c2")
	if err != nil {
		t.Fatal(err)
	}
	forked, _ := store.LoadSession(id)
	if !forked.TitleLocked || forked.ParentID != "" || forked.SourceType != "" || forked.SourceID != "" {
		t.Fatalf("forked = %+v", forked)
	}
	forked.RuntimeRef.AdditionalDirectories[0].Cwd = "changed"
	if reloaded, _ := store.LoadSession(source.ID); reloaded.RuntimeRef.AdditionalDirectories[0].Cwd == "changed" {
		t.Fatal("additional directories are shared with the source thread")
	}
}
