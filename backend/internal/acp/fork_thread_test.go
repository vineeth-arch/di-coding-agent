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
