package acp

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/charmbracelet/log"
	jsonstore "github.com/gluonfield/jaz/backend/internal/storage/json"
)

func TestDrainingManagerRefusesNewTurns(t *testing.T) {
	store, err := jsonstore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	manager := NewManager(store, Config{}, log.New(io.Discard))
	manager.Drain()
	if _, err := manager.Spawn(context.Background(), SpawnRequest{}); !errors.Is(err, ErrClosed) {
		t.Fatalf("Spawn while draining = %v, want %v", err, ErrClosed)
	}
}
