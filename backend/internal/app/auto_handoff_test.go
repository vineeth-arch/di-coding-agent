package app

import (
	"context"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/failover"
	"github.com/gluonfield/jaz/backend/internal/providershub"
	"github.com/gluonfield/jaz/backend/internal/storage"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

type pauseCounter struct{ paused, switched int }

func (p *pauseCounter) PauseAndQuiesce(context.Context, string) error { p.paused++; return nil }
func (p *pauseCounter) AgentFor(id string) (string, bool)             { return id, true }
func (p *pauseCounter) SwitchAgent(context.Context, string, failover.ModelChoice) error {
	p.switched++
	return nil
}

type oneProvider struct{}

func (oneProvider) List(context.Context) ([]providershub.ProviderView, error) {
	return []providershub.ProviderView{{ID: "claude", Enabled: true, Health: providershub.HealthReady, Mode: providershub.ModeSubscription}}, nil
}

// An automatic handoff follows a turn that already ended, so anything running
// by then is newer and must not be cancelled.
func TestAutomaticHandoffNeverCancelsARunningTurn(t *testing.T) {
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	runtime := &pauseCounter{}
	hook := newAutoFailoverHook(store, failover.NewService(store, oneProvider{}, nil, runtime), nil)
	_, _, notice, ok := hook.TryAutoFailover(context.Background(), storage.Session{
		ID: "t", RuntimeRef: &storage.RuntimeRef{Agent: "codex"},
	}, "usage_limit_reached", true)
	if !ok || runtime.switched != 1 || runtime.paused != 0 {
		t.Fatalf("ok=%v %q paused=%d switched=%d", ok, notice, runtime.paused, runtime.switched)
	}
}

func TestSuggestFallbackTellsTheUserWhichProvider(t *testing.T) {
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	runtime := &pauseCounter{}
	service := failover.NewService(store, oneProvider{}, nil, runtime)
	policy := failover.DefaultPolicy()
	policy.Mode = failover.ModeSuggestFallback
	if _, err := service.SavePolicy(policy); err != nil {
		t.Fatal(err)
	}
	_, _, notice, ok := newAutoFailoverHook(store, service, nil).TryAutoFailover(context.Background(), storage.Session{
		ID: "t", RuntimeRef: &storage.RuntimeRef{Agent: "codex"},
	}, "usage_limit_reached", true)
	if ok || runtime.switched != 0 || !strings.Contains(notice, "claude") {
		t.Fatalf("ok=%v switched=%d notice=%q", ok, runtime.switched, notice)
	}
}
