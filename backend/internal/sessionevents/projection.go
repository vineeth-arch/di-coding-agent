package sessionevents

import "github.com/gluonfield/jaz/protocol"

type (
	ProjectionOp = protocol.ProjectionOp
	Projector    = protocol.Projector
	Annotator    = protocol.Annotator
)

const (
	ProjectionAppend  = protocol.ProjectionAppend
	ProjectionReplace = protocol.ProjectionReplace
)

var (
	NewProjector                  = protocol.NewProjector
	EnsureStatelessProjection     = protocol.EnsureStatelessProjection
	NeedsProjection               = protocol.NeedsProjection
	NeedsProviderSubagentSnapshot = protocol.NeedsProviderSubagentSnapshot
	LatestACPTurn                 = protocol.LatestACPTurn
	ProviderSubagentProjectionKey = protocol.ProviderSubagentProjectionKey
	StorageCoalesceKey            = protocol.StorageCoalesceKey
)

// MergeProviderSubagentEvent overlays next on prev. Zero/empty fields report no
// change, so Steps and RecentSteps carry over from prev like the other fields.
func MergeProviderSubagentEvent(prev, next ProviderSubagentEvent) ProviderSubagentEvent {
	merged := protocol.MergeProviderSubagentEvent(prev, next)
	if next.Steps == 0 {
		merged.Steps = prev.Steps
	}
	if len(next.RecentSteps) == 0 {
		merged.RecentSteps = prev.RecentSteps
	}
	return merged
}

// CompleteProviderSubagentSnapshot completes next with the previous record's
// fields, including step progress, when both share a projection key.
func CompleteProviderSubagentSnapshot(previous, next Event) Event {
	completed := protocol.CompleteProviderSubagentSnapshot(previous, next)
	if completed.ProviderSubagent == nil || previous.ProviderSubagent == nil || next.ProviderSubagent == nil ||
		previous.ProjectionKey == "" || previous.ProjectionKey != next.ProjectionKey {
		return completed
	}
	subagent := MergeProviderSubagentEvent(*previous.ProviderSubagent, *next.ProviderSubagent)
	completed.ProviderSubagent = &subagent
	return completed
}
