package acp

import (
	"testing"
	"time"
)

// SetProviderRetryDelays shortens the waits before a failed turn's
// continuations for one test.
func SetProviderRetryDelays(t testing.TB, delays ...time.Duration) {
	previous := providerRetryDelays
	providerRetryDelays = delays
	t.Cleanup(func() { providerRetryDelays = previous })
}

// SetAgentAnswerLimit shortens how long a starting agent may stay silent.
func SetAgentAnswerLimit(t testing.TB, limit time.Duration) {
	previous := agentAnswerLimit
	agentAnswerLimit = limit
	t.Cleanup(func() { agentAnswerLimit = previous })
}

// SetUnwatchedPermissionLimit shortens how long an unwatched supervised thread
// waits for an answer.
func SetUnwatchedPermissionLimit(t testing.TB, limit time.Duration) {
	previous := unwatchedPermissionLimit
	unwatchedPermissionLimit = limit
	t.Cleanup(func() { unwatchedPermissionLimit = previous })
}
