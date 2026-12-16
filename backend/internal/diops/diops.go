// Package diops is the narrow surface DI services (registry, devstudio,
// session recovery) need from the HTTP server. The server is built after the
// DI services, so services hold a Late binder that the server fills in.
package diops

import (
	"context"
	"errors"
	"sync"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

// ErrUnbound is returned when a DI service calls the server before it is bound.
var ErrUnbound = errors.New("server operations are not available yet")

type Ops interface {
	// CreateLocalThread starts a native agent thread in cwd and sends prompt as
	// its opening message. agent may be empty for the default agent.
	CreateLocalThread(ctx context.Context, cwd, agent, title, prompt string) (sessionID string, err error)
	QueueInternalTurn(ctx context.Context, delivery storage.TurnDelivery) error
	// PostNotice appends a visible, non-turn assistant notice to a thread.
	PostNotice(sessionID, text string) error
	RefreshMCP()
	ActiveWorkspaceID() string
}

// TurnFinishedFunc observes every finished turn.
type TurnFinishedFunc func(sessionID string, failed bool)

// Late is an Ops that forwards to the server once Bind is called.
type Late struct {
	mu       sync.RWMutex
	ops      Ops
	finished []TurnFinishedFunc
}

func (l *Late) Bind(ops Ops) {
	l.mu.Lock()
	l.ops = ops
	l.mu.Unlock()
}

func (l *Late) get() (Ops, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	if l.ops == nil {
		return nil, ErrUnbound
	}
	return l.ops, nil
}

// OnTurnFinished registers fn; safe to call before Bind.
func (l *Late) OnTurnFinished(fn TurnFinishedFunc) {
	l.mu.Lock()
	l.finished = append(l.finished, fn)
	l.mu.Unlock()
}

// FireTurnFinished is called by the server when a turn ends.
func (l *Late) FireTurnFinished(sessionID string, failed bool) {
	l.mu.RLock()
	fns := append([]TurnFinishedFunc(nil), l.finished...)
	l.mu.RUnlock()
	for _, fn := range fns {
		fn(sessionID, failed)
	}
}

func (l *Late) CreateLocalThread(ctx context.Context, cwd, agent, title, prompt string) (string, error) {
	ops, err := l.get()
	if err != nil {
		return "", err
	}
	return ops.CreateLocalThread(ctx, cwd, agent, title, prompt)
}

func (l *Late) QueueInternalTurn(ctx context.Context, delivery storage.TurnDelivery) error {
	ops, err := l.get()
	if err != nil {
		return err
	}
	return ops.QueueInternalTurn(ctx, delivery)
}

func (l *Late) PostNotice(sessionID, text string) error {
	ops, err := l.get()
	if err != nil {
		return err
	}
	return ops.PostNotice(sessionID, text)
}

func (l *Late) RefreshMCP() {
	if ops, err := l.get(); err == nil {
		ops.RefreshMCP()
	}
}

func (l *Late) ActiveWorkspaceID() string {
	if ops, err := l.get(); err == nil {
		return ops.ActiveWorkspaceID()
	}
	return storage.LocalWorkspaceID
}
