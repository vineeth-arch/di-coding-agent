package app

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/charmbracelet/log"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/sessionlock"
	"github.com/gluonfield/jaz/backend/internal/storage/sqlite"
	"go.uber.org/fx/fxtest"
)

// fx skips every later stop hook once its context ends, so a job that does not
// stop must be given up on long before that.
func TestStopGivesUpOnAStuckRecovery(t *testing.T) {
	store, err := sqlite.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	lc := fxtest.NewLifecycle(t)
	stuck, release := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(release) })
	StartSessionRecovery(lc, store, nil, sessionlock.New(), sessionevents.New(), log.New(io.Discard), func(context.Context) error {
		close(stuck)
		<-release
		return nil
	})
	lc.RequireStart()
	<-stuck
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := lc.Stop(ctx); err != nil {
		t.Fatalf("stop = %v", err)
	}
}

// A panic in a background job ends that job, not the process.
func TestAPanicInABackgroundJobIsContained(t *testing.T) {
	store, err := sqlite.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	lc := fxtest.NewLifecycle(t)
	ran := make(chan struct{})
	StartSessionRecovery(lc, store, nil, sessionlock.New(), sessionevents.New(), log.New(io.Discard), func(context.Context) error {
		close(ran)
		panic("boom")
	})
	interval := botWatchInterval
	botWatchInterval = time.Millisecond
	t.Cleanup(func() { botWatchInterval = interval })
	recovered := make(chan struct{})
	close(recovered)
	// A nil service panics on its first check.
	StartBotTaskWatch(lc, nil, recovered)
	lc.RequireStart()
	<-ran
	time.Sleep(200 * time.Millisecond)
	lc.RequireStop()
}
