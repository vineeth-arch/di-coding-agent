// Package projectscripts runs a project's setup and dev commands. A command
// never runs until the person approved its exact text for that repository.
package projectscripts

import (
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
	swept     sync.WaitGroup

	mu       sync.Mutex
	runs     map[string]*process // by folder and command
	stopping bool
}

// NewService keeps its logs and process records under root, the data folder.
func NewService(store Store, root string) *Service {
	return &Service{store: store, root: root, runs: map[string]*process{}}
}
