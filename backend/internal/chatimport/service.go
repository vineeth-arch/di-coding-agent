// Package chatimport copies old Claude Code and Codex chats into threads. It
// only ever reads the originals.
package chatimport

import "github.com/gluonfield/jaz/backend/internal/storage"

type Store interface {
	storage.SettingsStorage
	LoadSession(id string) (storage.Session, error)
}

type Service struct {
	home  string
	store Store
}

// NewService reads chats below home, the person's home folder.
func NewService(home string, store Store) *Service { return &Service{home: home, store: store} }
