# Build Status — Design Insaeit Agent

## 2026-12-29 — v0.1.25 built and checked

- DMG `frontend/dist/Design Insaeit Agent-0.1.25-arm64.dmg`, SHA-256 `c58547d37455b2d23cf207db533fc93de19a024299de0f36011ec192bbebe023`, ad-hoc signed. Launch and signature checks passed. Built with Bun 1.4.0 (CI uses 1.4.4).
- All 18 drills passed against the backend inside the packaged app.
- 2-hour soak of the same backend code: 1421/1421 turns, 120/120 routine runs, memory 68 to 70 MB, 142 forced restarts with nothing lost or repeated. The planned 24-hour run did not finish (the Mac restarted after about 13 hours).
- Left: the owner reviews and merges PR 2; publishing adapter copies needs their approval.

## 2026-12-23 — v0.1.16 Codex/Ollama switch fixes

- Live QA on installed v0.1.15 found: preflight demanded an OpenAI API key from Codex (ChatGPT sign-in), blocking every Codex switch; preflight route missing from `knownSessionAction` (404, picker treated as ready); inherited Codex `xhigh` effort blocked switching to Ollama. All fixed with tests. Ollama duplicate ids collapsed.
- v0.1.15 ad-hoc build was unlaunchable (hardened runtime without Team ID rejects Electron Framework). Build script now uses `build/entitlements.adhoc.mac.plist` (disable-library-validation) for ad-hoc builds and runs a launch check.
- Live on v0.1.15: Codex+Ollama turn completed (about 6 min, qwen3.5:9b is slow under Codex's prompt); Ollama-stopped switch refused with fix text; idle switch immediate.
- Packaged v0.1.16, launch check passed, deep/strict signature verified on app and mounted DMG (SHA-256 `17d8fe339f42a52728358b95925515fb24eea735de75f3a92f7f64c3bc56c14e`).

## 2026-12-23 — v0.1.15 model switching rebuilt

- Pending model selection moved to `threads.pending_agent` (migration 0127) and committed only at next-turn admission (`claimNextTurn` → `CommitPendingThreadModel`); turn finish no longer applies it, fixing interrupted turns wedging as running. Handover now built from events (assistant text + tool results, cut at the switch). Launch failure after a switch reverts once with a notice; unapplicable pending picks are dropped with a notice; live same-agent rejection restarts with context.
- Catalog: OpenRouter lazy load with 30 s failure cache; Ollama/LM Studio/MLX probe with last-good cache; `POST /v1/sessions/:id/agent/model/preflight`, also enforced by the switch endpoint. Full-screen picker with preflight, pending badge and revert notice.
- Passed: full `go test ./...` except baseline TestProcessEnvUsesHostHomeForClaude, TestProbeReadinessRequiresClaudeExecutable, TestApprovedPlanClearsTurnPlanIntent, TestDICodingRoutesEndToEnd; `go vet ./...`; frontend typecheck and 172 session tests.
- Packaged v0.1.15, re-signed ad hoc with entitlements, rebuilt DMG (SHA-256 `cc358a76fd0d0039e17e0bc0916cd61497badd3859f5d2c2ec43f4d737aca539`); deep/strict signature verified on app and mounted DMG.

## 2026-12-23 — v0.1.14 non-provider model-switch fix candidate

- Fixed `"unknown model provider \"claude\""` (and other non-provider agents such as Grok) during idle/running `ThreadModelPicker` and `SetThreadModel` switches by normalizing agent-own-name providers via `requestedModelProvider` in `SetThreadModel`, `SetIdleThreadModel`, `ResolveNextThreadModel`, `switchAgentWithContext`, and `spawnConfig`.
- Matched context-tagged live model options (e.g. `opus[1m]` vs `opus`) in `setConfigCategory`, routed launch-configured non-native providers through context-preserving restart on model change, and fixed `ThreadModelPicker` baseline provider comparison, error clearing, and fallback current-model display.
- Passed: focused ACP/server/SQLite/sessionview `-race` tests, `go test ./internal/modelcatalog ./internal/server ./internal/provider ./internal/httpapi/modelcapabilities ./internal/swarm`, `go vet ./...`, frontend `tsc` typecheck, targeted ESLint, and `bun test`.
- Built and packaged `v0.1.14`; re-signed `Design Insaeit Agent.app` ad hoc with entitlements, regenerated `Design Insaeit Agent-0.1.14-arm64.dmg` (SHA-256 `8f10f2df1025f367f93fad4fb1429ef41fdd989448813860689d7e8e5158dc7d`), and verified deep/strict signatures on both disk and mounted DMG. Installed app remains `v0.1.13` pending user install/relaunch.

## 2026-12-23 — v0.1.13 installed

- Backed up v0.1.12, installed and relaunched v0.1.13. Installed app signature and backend health verified.
- Live Codex checks passed: pending selection during a response, target application after stopping, immediate idle selection, and subsequent responses/context retention on both tested models (`gpt-6-astra`, `gpt-6.3-astra`).
- Backup and full evidence paths are in HANDOFF.md. GitHub push/release and merge remain pending authorization.

## 2026-12-22 — v0.1.13 model-switch candidate

- `feat/queued-model-switch` in `di-coding-agent-model-switch`: large blocking model dialog, durable next-turn selection, queue ordering, restart/resume preservation and bounded context transfer. Includes the preceding plan-approval repair.
- Focused race regressions, swarm model test, vet, frontend typecheck/lint, desktop/web builds and isolated backend health smoke passed. Browser interaction checks used the actual UI with a simulated backend.
- Installed app observed at v0.1.12; v0.1.13 installation and authenticated provider verification are pending. Full-suite baseline failures are documented in HANDOFF.md.
- v0.1.13 DMG checksum and the contained app's deep/strict signature both verified after local ad-hoc signing.

## 2026-12-22 — Isolated v0.1.11 plan-approval candidate

- Branch `fix/plan-approval-review` in sibling worktree `di-coding-agent-plan-approval`.
- Repairs proposal event delivery/persistence, displays full plans, preserves mode-switch approval controls and removes Antigravity's blanket permission bypass.
- Candidate packaging and checks recorded in HANDOFF.md; installation and live UI/native turn verification are pending fresh approval. Installed app remains v0.1.10.
- v0.1.11 DMG and its contained app signature verified. Focused ACP tests with race detection, vet and full server suite pass; full ACP suite retains three baseline failures detailed in HANDOFF.md.

- **Repository**: `di-coding-agent (repo root)`
- **Upstream Foundation**: `gluonfield/jaz` tag `v0.0.323` (`bc26db013`)
- **Packaged App**: `frontend/dist/mac-arm64/Design Insaeit Agent.app` (`com.designinsaeit.dicoding`)
- **Packaged DMG**: `frontend/dist/Design Insaeit Agent-<version>-arm64.dmg` (auto-incremented per `./scripts/build-macos.sh` build)
- **Data Root**: `~/.dicoding` | **Loopback**: `127.0.0.1:5399`

## Phase Progress

| Phase | Status | Notes |
|---|---|---|
| Phase 0 — Read-Only System Audit | Complete | macOS 27.0.1 arm64, 24 GB RAM, 25 GiB free; Go 1.27.5, sqlc 1.31.1, CodexBar 0.87.0, Bun 1.4.0 installed |
| Phase A — Upstream Fork & Baseline Build | Complete | `v0.0.323` checked out on `main`; baseline Go + Electron/React builds verified |
| Phase B — Identity Isolation & Governance | Complete | Isolated `com.designinsaeit.dicoding`, port `5399`, `~/.dicoding`, Keychain service, disabled auto-updaters, all governance docs & scripts |
| Phase C — Unified Provider Manager | Complete | `internal/providershub`, `LM Studio` & `MLX` catalog entries, dynamic discovery, connection tests, paid-API opt-in disabled by default |
| Phase D — Live Quota Dashboard (`CodexBar`) | Complete | `internal/quota` wrapping `codexbar` 0.87.0 concurrently, local token provenance, `Unknown`/stale separation, threshold alerts |
| Phase E — Session Continuity & Safe Failover | Complete | `internal/failover`, Harness Remote portable authority/workspace evidence, live `Server.HandleACPTurnFinished` automatic same-session handoff hook, 8 routing modes, auth-vs-quota classifier, 13-step safe handoff, consequential-op guard, loop guard |
| Phase F — Universal Plugin & Skill Registry | Complete | `internal/registry`, non-destructive scan of 189+ local skills/MCPs, duplicate detection, backup/rollback, Rulesync export |
| Phase G — Developer Studio, Local Models & Mobile UI | Complete | `internal/devstudio`, worktree-isolated "Improve Design Insaeit Agent", protected security-path guard, 11 role presets, `/studio` UI, responsive web bundle (`dist-web/`) |
| Phase J — Testing & Packaging | Complete | Custom Design Insaeit squircle `icon.icns`, Go unit + server auto-failover integration tests, live packaged backend & Electron UI verification, `Design Insaeit Agent.app` & `.dmg` |
| Phase K — Handover Bundle & Registry Port | Complete | Ran `install.sh all --plugins`; ported 166 skill dirs into `~/.dicoding/skills`, 72 Claude/Codex/Cursor/Gemini plugins into `~/.dicoding/plugins` + `plugin_state`, global `AGENTS.md`, and 11 non-secret MCP servers; updated `skills.LoadFromPluginsDir` for `canonical/skills`, expanded `registry.Service.Discover` across Claude/Codex/Cursor/Gemini, and removed Studio Registry caps |

## 2026-12-16 — iPhone PWA over Tailscale
- `frontend/vite.web.config.ts` proxy now targets 127.0.0.1:5399 (was 5299).
- `scripts/mobile.sh`: builds `dist-web`, runs `vite preview` on 127.0.0.1:4173, exposes via `tailscale serve` HTTPS. Verified page + proxied `/health` 200 locally. Live at the tailnet HTTPS URL; `preview.allowedHosts` permits `.ts.net` (Vite otherwise 403s).

## 2026-12-16 — Local GitHub repos, live model switching, Finder picker
- `/v1/github/{status,repos,clone}` served locally from the `gh` login (`internal/github`); clone goes to `~/Vibe Code/<repo>`, then the folder is added to the project.
- GitHub MCP plugin: `bearer_token_env_var` parsed; `GITHUB_PAT_TOKEN` falls back to `gh auth token` in the backend only (no OAuth/DCR).
- `POST /v1/sessions/{id}/agent/model`: same agent → SetModel; other agent → handoff with context prompt; 409 while a turn runs. Header chip is now a picker (`ThreadModelPicker.tsx`).
- Failover classifier uses real Claude/Codex limit strings, detects limit-only replies, resets handoff cap after a good turn, only targets runnable agents.
- "Add folder" opens native Finder picker when backend is local.
