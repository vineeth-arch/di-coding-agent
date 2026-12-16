# Test Report — Design Insaeit Agent (`0.1.0`)

Date: 2026-12-16
Host: MacBook Air M4 (`arm64`), 24 GB RAM, macOS `27.0.1` (`26A434`)
Upstream Foundation: `gluonfield/jaz` `v0.0.323` (`bc26db013`)

## 1. Automated Go Backend Tests

Executed after final backend edits:
```bash
cd backend && go test ./internal/quota/... ./internal/providershub/... ./internal/failover/... ./internal/registry/... ./internal/devstudio/... ./internal/server/... ./internal/app/... ./cmd/jaz/... -count=1
```
All packages passed (`exit 0`):
- `internal/quota` — CodexBar JSON parsing (`codex`, `claude`), `Unknown` handling without fabricated numbers, stale snapshot marking, threshold alerts (25% / 15% / 10% / exhausted).
- `internal/providershub` — Paid API disabled by default + explicit opt-in persistence, Ollama `/v1/models` + `/api/show` tool capability & 24 GB concurrency warning, connection tests.
- `internal/failover` — Strict auth-error vs quota-exhaustion classification, uncertain consequential command pause guard (`git push`), Harness Remote portable boundary controls (`source_authority=invalidated`, `target_authorization=re_evaluate`, `attachments=not_transferred`) and exact-workspace vs `workspace_diverged` check, disposable Git repo multi-step handoff retaining uncommitted `feature.go`, secret redaction, paid-API skip.
- `internal/server` (`auto_failover_test.go`) — Real SQLite + `Server.HandleACPTurnFinished` automatic same-session handoff test confirming quota exhaustion switches the session's active agent and enqueues bounded continuation in the same thread, while `401 unauthorized` auth errors do not fail over.
- `internal/registry` — Non-destructive discovery across Claude/Codex/Antigravity, duplicate conflict flagging, timestamped backup & rollback, secret stripping on MCP import, Rulesync export.
- `internal/devstudio` — Worktree isolation for "Improve DI Coding", protected security-path block (`backend/internal/server/auth.go`), approval & worktree rollback, 11 role presets.
- `internal/app` (`TestDICodingRoutesEndToEnd`) — Real SQLite store + HTTP handler integration across `/v1/di/providers`, `/v1/di/failover/handoff`, `/v1/di/checkpoints/{session}/export`, `/v1/di/devstudio/propose`, and `/v1/di/agents/stop-all`.
- `cmd/jaz` — Server wiring & disabled upstream binary self-update behavior.

## 2. Frontend TypeScript, Build & Packaging

- `cd frontend && bun run typecheck` (`tsconfig.web.json` & `tsconfig.node.json`): **Passed** (0 errors).
- `./scripts/build-macos.sh`: **Passed** — built Go backend binary, native macOS Swift helpers (`jaz-dictation`, `jaz-notch`, `jaz-keychain`), `electron-vite` main/preload/renderer bundles, responsive web bundle (`frontend/dist-web/`), `Design Insaeit Agent.app` (`arm64`), and `Design Insaeit Agent-0.1.0-arm64.dmg`.
- Note on upstream baseline `bun test`: 650/698 passed on upstream baseline (`v0.0.323`); 48 upstream fixture failures were caused by URL-encoded space (`Vibe%20Code`) in upstream esbuild test fixtures and pre-existing `electron` mock resolution, not regressions from DI Coding changes.

## 3. Live Packaged Verification

- **Packaged Backend Binary (`Design Insaeit Agent.app/Contents/Resources/bin/jaz`)**:
  - Verified `/health` on `127.0.0.1:5399` against isolated scratch root.
  - `/v1/di/providers` returned all 14 providers (`codex` ready with 9 models; `ollama` ready with 3 live local models; `openai` & `openrouter` disabled with `paid_api_enabled: false`; `lmstudio` & `mlx` offline).
  - `/v1/di/quota` returned live CodexBar `0.87.0` data (`claude` 100% session / 74% weekly remaining; `codex` 0% session / 69% weekly remaining; `antigravity` offline/unknown without fabricated values).
  - `/v1/di/registry` discovered 189 local skills/commands/MCP entries non-destructively.
  - `/v1/di/devstudio` returned 11 role presets and 12 CLI/tool integration checks.
- **Real Subscription CLI Check**:
  - Observed `claude -p "Reply with exactly: OK"` initially hit session limit (until 5:40 PM IST), then succeeded with `OK` immediately after reset.
- **Packaged Electron App (`Design Insaeit Agent.app`)**:
  - Verified window boot, backend spawn on `127.0.0.1:5399`, isolated PID file in `~/Library/Application Support/Design Insaeit Agent/`, and rendered Studio tabs (`Providers & Models`, `Quota & Failover`, `Skills & MCP Registry`, `Developer Studio`) via Playwright Electron at `1280×800`.
- **Signing Limitation**:
  - No Apple Developer ID Application certificate is present in Keychain (`0 valid identities found`), so `Design Insaeit Agent.app` is locally ad-hoc signed and not notarized.
