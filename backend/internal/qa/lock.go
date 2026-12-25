package qa

import "sync"

var running sync.Map // project id -> struct{}

// TryLock takes the process-wide QA run lock for a project. HTTP and MCP runs
// share it so only one QA run per project executes at a time. When ok is true
// the caller must call release exactly once (extra calls are harmless).
func TryLock(projectID string) (release func(), ok bool) {
	if _, busy := running.LoadOrStore(projectID, struct{}{}); busy {
		return nil, false
	}
	var once sync.Once
	return func() { once.Do(func() { running.Delete(projectID) }) }, true
}
