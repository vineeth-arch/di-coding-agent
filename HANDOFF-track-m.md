# HANDOFF track M: run_qa MCP tool and shared debug prompt

Integrator lines (not applied; `dicoding.go` and `serve.go` are outside track M).

1. `backend/internal/app/dicoding.go`, next to the other qa routes (around line 245):

```go
{Pattern: "POST /v1/di/projects/{id}/qa/debug-prompt", Handler: http.HandlerFunc(qah.DebugPrompt)},
```

Body `{markdown}` (application/json, max 256 KB) returns `{prompt}`. It does not touch the project, so it needs no folder lookup.

2. `backend/cmd/jaz/serve.go`, `newMemoryService`, right after the `svc.SetDecisions(...)` line (about line 241):

```go
if localProjects != nil {
	svc.SetQA(localProjects)
}
```

`*projects.Service` already satisfies `memoryservice.QAFolders` via `StartFolder`. `run_qa` registers only when both `SetQA` and `SetDecisions` have been called.

Notes: the HTTP `Run` handler and `run_qa` share `qa.TryLock(projectID)`, so they exclude each other (HTTP returns 409 `qa_run_in_progress`; the tool returns a tool error). `Handler.running` no longer exists. `RemoveMCPTools` also removes `run_qa`. The frontend can call `qa.DebugPrompt` via the new route and start the debug thread with the returned prompt.
