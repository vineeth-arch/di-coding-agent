# Wave 9 contract (Opus-owned; lanes read, never edit)

Shared files changed in the contract commit:
- `protocol/events.go`: `ACPToolCall.Compaction *ACPCompaction` (`trigger, pre_tokens, post_tokens, duration_ms`); `ACPToolRuntime.Background bool`.
- `protocol/agent_session.go`: `AgentSession.StatusLine string` (`status_line`).
- Generated: `protocol/openapi.json`, `frontend/src/renderer/src/lib/api/canonicalThreadTypes.ts` (run `go generate ./...` in `protocol/`; never hand-edit).
- `backend/internal/storage/sqlite/migrations/0129_claude_parity.sql`: `threads.pure_mode INTEGER NOT NULL DEFAULT 0`; table `thread_checkpoints(id, thread_id, message_id, commit_sha, created_at)`.
- `backend/internal/server/canonical_threads.go`: routes registered.
- `backend/internal/server/claude_parity.go`: 501 stubs. **Lane A owns this file's bodies.**

Routes:
- `GET  /v1/threads/{id}/checkpoints` → `{"checkpoints":[{"id","message_id","commit_sha","created_at"}]}`
- `POST /v1/threads/{id}/rewind` body `{"checkpoint_id","restore":"both"|"code"|"conversation"}` → `{"thread_id"}`
- `PUT  /v1/threads/{id}/pure-mode` body `{"enabled":bool}` → `{"enabled":bool}`

Off-limits until wave8/local-proxy lands (uncommitted edits by another session): `backend/internal/acp/{process,mcp_servers,manager,lifecycle,codex_config,turn_context}.go`. Lane A puts logic in new files and leaves the call-site wiring for Opus.
