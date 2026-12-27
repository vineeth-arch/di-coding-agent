package acp

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/log"
	jsonstore "github.com/gluonfield/jaz/backend/internal/storage/json"
)

func TestCloseGivesUpOnAStuckTurnAndSaysWhich(t *testing.T) {
	store, err := jsonstore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	manager := NewManager(store, Config{}, log.New(&out))
	job := &jobState{Job: Job{ID: "thread", State: StateRunning}}
	job.turn = &activeTurn{done: make(chan struct{})}
	manager.jobsByID["thread"] = job
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		manager.CloseContext(ctx)
	}()
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("Close still waits for a turn that never ends")
	}
	if !strings.Contains(out.String(), "turn of thread") {
		t.Fatalf("log does not name the step that was cut off: %s", out.String())
	}
}
