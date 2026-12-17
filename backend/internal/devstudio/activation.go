package devstudio

import "context"

// BuildActivator builds the immutable reviewed Git tree and retains a recoverable
// installed bundle backup. A successful activation does not imply a process restart.
type BuildActivator interface {
	Activate(ctx context.Context, worktree, proposalID, reviewedTree string) (activationRef, buildLog string, err error)
	Rollback(ctx context.Context, activationRef string) error
	Available() bool
}

func (s *Service) SetActivator(activator BuildActivator) { s.activator = activator }
func (s *Service) ActivationAvailable() bool             { return s.activator != nil && s.activator.Available() }
