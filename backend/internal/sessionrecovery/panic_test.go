package sessionrecovery

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/log"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/sessionlock"
	"github.com/gluonfield/jaz/backend/internal/storage"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

func TestAPanicResumingOneChatFailsOnlyThatChat(t *testing.T) {
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	ids := map[string]string{}
	for _, slug := range []string{"broken", "fine"} {
		session, err := store.CreateSession(storage.CreateSession{Slug: slug})
		if err != nil {
			t.Fatal(err)
		}
		session.Status = storage.StatusInterrupted
		if err := store.SaveSession(session); err != nil {
			t.Fatal(err)
		}
		ids[slug] = session.ID
	}
	runtime := failingRuntime{store: store, testRuntime: func(_ context.Context, id string) error {
		if id == ids["broken"] {
			panic("boom")
		}
		return store.UpdateSessionStatus(id, storage.StatusIdle, "", time.Time{})
	}}
	if err := Resume(t.Context(), store, runtime, sessionlock.New(), sessionevents.New(), log.New(io.Discard)); err != nil {
		t.Fatal(err)
	}
	broken, err := store.LoadSession(ids["broken"])
	if err != nil {
		t.Fatal(err)
	}
	fine, err := store.LoadSession(ids["fine"])
	if err != nil {
		t.Fatal(err)
	}
	if fine.Status != storage.StatusIdle || broken.Status != storage.StatusError || !strings.Contains(broken.Error, "boom") {
		t.Fatalf("fine = %q, broken = %q %q", fine.Status, broken.Status, broken.Error)
	}
}
