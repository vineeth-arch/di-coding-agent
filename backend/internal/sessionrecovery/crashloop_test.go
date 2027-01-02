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

// A resume that takes the process down leaves the chat interrupted, so every
// later start would try it again.
func TestATurnWhoseResumeKeepsKillingTheProcessIsGivenUp(t *testing.T) {
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	session, err := store.CreateSession(storage.CreateSession{Slug: "chat"})
	if err != nil {
		t.Fatal(err)
	}
	session.Status = storage.StatusInterrupted
	if err := store.SaveSession(session); err != nil {
		t.Fatal(err)
	}
	resumes := 0
	// The turn never ends, as when the process dies while it runs.
	runtime := failingRuntime{testRuntime: func(context.Context, string) error { resumes++; return nil }, store: store}
	start := func() {
		t.Helper()
		if err := Resume(t.Context(), store, runtime, sessionlock.New(), sessionevents.New(), log.New(io.Discard)); err != nil {
			t.Fatal(err)
		}
	}
	for range 4 {
		start()
	}
	failed, err := store.LoadSession(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if resumes != 3 || failed.Status != storage.StatusError || !strings.Contains(failed.Error, "retry") {
		t.Fatalf("resumes = %d, status = %q, error = %q", resumes, failed.Status, failed.Error)
	}

	// The user's retry of a turn given up on is tried again after a crash.
	if err := store.UpdateSessionStatus(session.ID, storage.StatusInterrupted, "", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if start(); resumes != 4 {
		t.Fatalf("resumes of the retried turn = %d, want 1 more than 3", resumes)
	}
	if err := ForgetAll(store); err != nil {
		t.Fatal(err)
	}

	// A turn that finished, or a clean stop, starts the count again.
	for _, forget := range []func() error{
		func() error { return Forget(store, session.ID) },
		func() error { return ForgetAll(store) },
	} {
		if err := store.UpdateSessionStatus(session.ID, storage.StatusInterrupted, "", time.Time{}); err != nil {
			t.Fatal(err)
		}
		resumes = 0
		for range 2 {
			start()
		}
		if err := forget(); err != nil {
			t.Fatal(err)
		}
		for range 3 {
			start()
		}
		if resumes != 5 {
			t.Fatalf("resumes after forgetting = %d, want 5", resumes)
		}
		if err := ForgetAll(store); err != nil {
			t.Fatal(err)
		}
	}
}
