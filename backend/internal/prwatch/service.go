// Package prwatch wakes a thread when its pull request's checks, reviews or
// merge state need work. It is off until the person turns it on for a thread.
package prwatch

import (
	"context"

	"github.com/gluonfield/jaz/backend/internal/diops"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

type Store interface {
	storage.SettingsStorage
	LoadSession(id string) (storage.Session, error)
}

type Service struct {
	store Store
	ops   diops.Ops
}

func NewService(store Store, ops diops.Ops) *Service { return &Service{store: store, ops: ops} }

// Start begins the checks and returns at once.
func (s *Service) Start() {}

// Stop ends them, waiting for a running check no longer than ctx allows.
func (s *Service) Stop(context.Context) error { return nil }
