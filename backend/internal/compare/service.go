// Package compare remembers which threads answer the same prompt with
// different models, and checks there is room for their worktrees.
package compare

import "github.com/gluonfield/jaz/backend/internal/storage"

type Store interface {
	storage.SettingsStorage
	LoadSession(id string) (storage.Session, error)
}

type Service struct{ store Store }

func NewService(store Store) *Service { return &Service{store: store} }
