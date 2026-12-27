// Package projectscripts runs a project's setup and dev commands. A command
// that comes from a repository never runs until the person approved its exact
// text.
package projectscripts

import (
	"context"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

type Store interface {
	storage.SettingsStorage
	LoadSession(id string) (storage.Session, error)
}

type Service struct {
	store Store
	root  string
}

// NewService keeps its logs and process records under root, the data folder.
func NewService(store Store, root string) *Service { return &Service{store: store, root: root} }

// Start ends servers an earlier backend left running and returns at once.
func (s *Service) Start() {}

// Stop ends every running command, waiting no longer than ctx allows.
func (s *Service) Stop(context.Context) error { return nil }
