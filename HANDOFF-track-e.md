# Track E handoff: QA engine (`backend/internal/qa`)

Package API (no wiring done; I only touched `backend/internal/qa/**` and this file):

```go
suites, _ := qa.Detect(projectDir)                       // nothing is run
res, _    := qa.Run(ctx, projectDir, suites, qa.Options{}) // Timeout per suite (10m), MaxOutput
bundle, _ := qa.Evidence(ctx, projectDir, res)           // <=50 failures, <=64KB JSON, redacted
md := bundle.Markdown()                                  // for the debugging agent
```

Suite statuses from Detect: `available`, `unavailable` (Reason "dependencies not installed"), `present` (axe, informational, never run). Run reports unavailable suites as `status: "unavailable"`. Suite result statuses: passed, failed, timeout (our own per-suite deadline only), cancelled (caller context), error, unavailable. Vitest and Playwright run from the project node_modules/.bin binary (never npx); Run rebuilds every command from the suite kind and ignores any caller-supplied Command.

## Route to add (httpapi, not mine)

`POST /v1/di/projects/{id}/qa/run`

- Resolve `{id}` to the project's root dir with the existing project lookup. Reject if the dir is missing or outside the project root (use `pathsafe`).
- Body (all optional): `{"suites": ["go","vitest","playwright"], "timeout_seconds": 600}`. Filter `Detect` output by kind, clamp the timeout to 1..1800 s.
- Run `qa.Run` with the request context so a client disconnect kills the process group. Allow one QA run per project at a time (return 409 if one is running).
- Response: `200 {"suites": <Detect result>, "result": <Result>, "evidence": <EvidenceBundle>, "markdown": "<bundle.Markdown()>"}`. Failing tests are a 200, not an error.
- `GET /v1/di/projects/{id}/qa/suites` can return `Detect` alone (cheap, runs nothing).

## MCP tool `run_qa`

- Input: `{ "project_id": string, "suites"?: string[], "timeout_seconds"?: number }`.
- Output: the `markdown` text as the tool result (primary), with the evidence JSON as structured content.
- Description: "Run the project's own tests (go test, Vitest, Playwright) and return a failure evidence bundle. Never installs dependencies."
- Register it only for agents that already have project write access, since it executes project test code.

## Debugging-agent hand-off

When `bundle.Failures` is non-empty, pass `bundle.Markdown()` as the first message to the debugging agent. Attachment paths (screenshots, traces, videos) are absolute and verified to exist inside the project dir.

## Notes

- Suites run sequentially with a minimal env allowlist (PATH, HOME, TMPDIR, Go and Node vars; GOTOOLCHAIN=local and GOFLAGS=-mod=readonly unless set; GOPROXY userinfo stripped; CI=1). Parent secrets are not inherited.
- Timeouts and cancels send SIGTERM to the whole process group, then SIGKILL after 5 s; the group is also killed after a normal exit (Unix), so the `go test` child binary cannot hang Run. Windows builds compile but kill only the direct child.
- Secrets are masked via `internal/redact` plus AWS key ids (AKIA/ASIA), which `redact` lacks. Consider adding AKIA to `redact` itself later.
- `testdata/` fixtures contain nested go.mod files, so `./...` ignores them.
