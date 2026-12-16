# Architecture — DI Coding (Design Insaeit Agent)

DI Coding is a modular fork of `gluonfield/jaz` (Apache-2.0) preserving Jaz's decoupled client/server architecture while adding provider-independent continuity, quota intelligence, safe failover, universal skill/plugin management, and self-modification workflows.

## Runtime Topology

- **Local Go Server (`backend/cmd/jaz`)**: Binds `127.0.0.1:5399` by default (`DICODING_ADDR`), stores state in `~/.dicoding` (`DICODING_HOME`), exposes REST + SSE + WebSocket + MCP endpoints.
- **macOS Desktop Shell (`frontend/src/main` & `frontend/src/renderer`)**: Electron 45 + React 19 + TanStack Router/Query control surface (`DI Coding.app`, `com.designinsaeit.dicoding`).
- **Responsive Mobile Web (`frontend/vite.web.config.ts`) & `jaz-ios`**: Preserves Jaz wire routes while adding responsive mobile controls over Tailscale or localhost.

## DI Coding Extension Modules (Layered on Jaz)

1. **`backend/internal/quota` + `httpapi/quota`**: Wraps `codexbar` CLI (`usage --json`, `cost --json`, `guard --json`) with adaptive refresh, SQLite history, explicit provenance (`subscription_live`, `local_counted`, `cost_estimate`, `unknown`, `stale`), and threshold alerts (25% / 15% / 10% / exhausted).
2. **`backend/internal/failover` + `httpapi/failover` + `acp/switch_agent.go`**: Error taxonomy (distinguishing `auth_error` from `quota_exhausted`), 8 routing modes, 13-step safe handoff protocol, consequential-action idempotency guard, loop guard, and explicit cross-provider data allowlist.
3. **`backend/internal/registry` + `httpapi/registry`**: Non-destructive scanner for `~/.claude`, `~/.codex`, `~/.gemini`, `~/.agents`, `~/.config/opencode`, and `~/.jaz`, compatibility classification, canonical skill store, `rulesync`-compatible adapters, and timestamped backup/rollback.
4. **`backend/internal/devstudio` + `httpapi/devstudio`**: Worktree-isolated "Improve DI Coding" execution, automated test & diff preview, approval gate, rollback tags, and protected-path security guard blocking autonomous edits to auth/security/keychain/permission boundaries.
5. **Local Model & Provider Extensions (`internal/provider`, `internal/modelcatalog`)**: Explicit `paid_api_enabled: false` default guardrail, LM Studio (`127.0.0.1:1234/v1`) & MLX endpoint support, and 24 GB M4 unified-memory concurrency guardrails.
