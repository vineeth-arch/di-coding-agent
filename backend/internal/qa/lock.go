package qa

import (
	"strings"
	"sync"
)

var running sync.Map // project id -> struct{}

// TryLock takes the process-wide QA run lock for a project. HTTP and MCP runs
// share it so only one QA run per project executes at a time. When ok is true
// the caller must call release exactly once (extra calls are harmless). An
// empty (or whitespace) id is refused.
func TryLock(projectID string) (release func(), ok bool) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, false
	}
	if _, busy := running.LoadOrStore(projectID, struct{}{}); busy {
		return nil, false
	}
	var once sync.Once
	return func() { once.Do(func() { running.Delete(projectID) }) }, true
}
