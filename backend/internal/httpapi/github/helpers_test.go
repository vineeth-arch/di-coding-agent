package github

import (
	"fmt"

	githubcore "github.com/gluonfield/jaz/backend/internal/github"
)

func newService() *githubcore.Service { return githubcore.NewService() }
func errNotLoggedIn() error           { return fmt.Errorf("x: %w", githubcore.ErrNotLoggedIn) }
func errNotFound() error              { return fmt.Errorf("x: %w", githubcore.ErrNotFound) }
