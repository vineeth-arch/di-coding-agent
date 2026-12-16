# Implementation Plan — DI Coding

See the active execution tracker in `BUILD_STATUS.md` and architectural design in `ARCHITECTURE.md`.

## Execution Order

1. **A — Baseline Upstream Build**: `gluonfield/jaz` `v0.0.323` checked out with full history; baseline Go + Electron/React builds verified.
2. **B — Identity & Data Isolation**: `com.designinsaeit.dicoding`, `DI Coding.app`, `~/.dicoding`, port `127.0.0.1:5399`, Keychain isolation, disabled upstream auto-updater, reproducible scripts.
3. **C — Unified Provider Manager**: Native auth detection, LM Studio & MLX local discovery, dynamic model listing, connection health tests, paid-API opt-in guardrails (`false` by default).
4. **D — Live Subscription Quota Dashboard**: `internal/quota` wrapping `codexbar` (`0.87.0`) JSON output + SQLite history + provenance + threshold alerts (25% / 15% / 10% / exhausted).
5. **E — Universal Session Continuity & Safe Failover**: `internal/failover` + `acp/switch_agent.go` integration, error classifier, 8 routing modes, 13-step safe handoff, idempotency guard, loop guard, cross-provider allowlist.
6. **F — Universal Plugin & Skill Registry**: `internal/registry` non-destructive scanner (`~/.claude`, `~/.codex`, `~/.gemini`, `~/.agents`, `~/.config/opencode`, `~/.jaz`), canonical store, Rulesync-compatible export, backup & rollback.
7. **G — Developer Studio, Local Models & Mobile Web**: `internal/devstudio` ("Improve DI Coding" in isolated worktree + protected security paths), 24 GB M4 local model guidance, 16-route UI shell, responsive mobile web control.
8. **J — Verification & Packaging**: Automated unit/integration tests, disposable-repo failover test, minimal live multi-provider handoff verification, `DI Coding.app` & `.dmg` (`arm64`) build, `TEST_REPORT.md`.
