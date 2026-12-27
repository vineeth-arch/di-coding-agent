package acp

import (
	"encoding/json"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/storage"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

func TestApplyPureModeStripsJazAdditionsOnlyForPureThreads(t *testing.T) {
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	session, err := store.CreateSession(storage.CreateSession{Slug: "p", Runtime: storage.RuntimeACP})
	if err != nil {
		t.Fatal(err)
	}
	m := &Manager{store: store}
	servers := []json.RawMessage{json.RawMessage(`{"name":"jaztools"}`)}
	fresh := func() map[string]any {
		return map[string]any{"systemPrompt": map[string]any{"append": "jaz"}, "claudeCode": map[string]any{}}
	}

	meta, got := m.applyPureMode(session.ID, fresh(), servers)
	if _, ok := meta["systemPrompt"]; !ok || len(got) != 1 {
		t.Fatalf("normal thread lost Jaz additions: meta=%v servers=%d", meta, len(got))
	}

	if err := store.SetThreadPureMode(session.ID, true); err != nil {
		t.Fatal(err)
	}
	meta, got = m.applyPureMode(session.ID, fresh(), servers)
	if _, ok := meta["systemPrompt"]; ok || len(got) != 0 {
		t.Fatalf("pure thread kept Jaz additions: meta=%v servers=%d", meta, len(got))
	}
	if _, ok := meta["claudeCode"]; !ok {
		t.Fatal("pure mode dropped non-Jaz session options")
	}
}
