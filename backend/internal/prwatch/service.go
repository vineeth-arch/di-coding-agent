// Package prwatch wakes a thread when its pull request's checks, reviews or
// merge state need work. It is off until the person turns it on for a thread.
package prwatch

import (
	"context"
	"sync"
	"time"

	"github.com/gluonfield/jaz/backend/internal/diops"
	"github.com/gluonfield/jaz/backend/internal/github"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

const checkEvery = time.Minute

type Store interface {
	storage.SettingsStorage
	LoadSession(id string) (storage.Session, error)
}

type GitHub interface {
	CurrentPR(ctx context.Context, dir string) (github.PRRef, error)
	PRStatus(ctx context.Context, repo string, number int) (github.PRStatus, error)
	PRFeedback(ctx context.Context, repo string, number int) ([]github.PRFeedback, error)
	FailedLog(ctx context.Context, repo string, jobID int64) (string, error)
}

type Service struct {
	store Store
	ops   diops.Ops
	gh    GitHub
	now   func() time.Time
	every time.Duration

	// mu guards the stored records. It is never held while gh runs.
	mu     sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

func NewService(store Store, ops diops.Ops) *Service {
	return &Service{store: store, ops: ops, gh: github.NewService(), now: time.Now, every: checkEvery}
}

// Start begins the checks and returns at once.
func (s *Service) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	s.cancel, s.done = cancel, done
	go func() {
		defer close(done)
		ticker := time.NewTicker(s.every)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.check(ctx)
			}
		}
	}()
}

// Stop ends them, waiting for a running check no longer than ctx allows.
func (s *Service) Stop(ctx context.Context) error {
	if s.cancel == nil {
		return nil
	}
	s.cancel()
	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
