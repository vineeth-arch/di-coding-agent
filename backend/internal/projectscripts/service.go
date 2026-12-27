// Package projectscripts runs a project's setup and dev commands. A command
// never runs until the person approved its exact text for that repository.
package projectscripts

import (
	"context"
	"sync"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

type Store interface {
	storage.SettingsStorage
	LoadSession(id string) (storage.Session, error)
}

type Service struct {
	store     Store
	root      string
	approving sync.Mutex
}

// NewService keeps its logs and process records under root, the data folder.
func NewService(store Store, root string) *Service { return &Service{store: store, root: root} }

// Start ends servers an earlier backend left running and returns at once.
func (s *Service) Start() {}

// Stop ends every running command, waiting no longer than ctx allows.
func (s *Service) Stop(context.Context) error { return nil }

type Run struct{}

func (s *Service) runsIn(string) []Run { return []Run{} }
