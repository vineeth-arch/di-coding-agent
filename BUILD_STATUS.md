# Build Status — Design Insaeit Agent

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

## 2026-12-17 — "App is damaged" on downloaded DMG
- v0.1.6/v0.1.7 DMGs shipped an unsigned bundle (no `Contents/_CodeSignature`; main binary still the linker-signed `Electron` stub). With a custom `mac.sign` hook, `CSC_IDENTITY_AUTO_DISCOVERY=false` makes electron-builder skip signing silently, and quarantined downloads report "damaged".
- `scripts/build-macos.sh` now ad-hoc signs (`mac.identity=-`, hardened runtime off since ad-hoc has no Team ID for library validation) and fails the build unless `codesign --verify --deep --strict` passes.
- Ad-hoc still needs `xattr -dr com.apple.quarantine` or Settings → Privacy & Security → Open Anyway on download; only Developer ID + notarization removes that.

## 2026-12-17 — Developer ID signing + notarization in Release CI
- macOS job fails in seconds if `APPLE_CERTIFICATE_P12_BASE64`, `APPLE_CERTIFICATE_PASSWORD`, `APPLE_API_KEY_P8_BASE64` (secrets) or `APPLE_API_KEY_ID`, `APPLE_API_ISSUER` (variables) are missing.
- After packaging it requires a strict `codesign` pass, a `Developer ID Application` authority, a stapled ticket and `spctl` acceptance; a custom `mac.sign` hook otherwise lets electron-builder skip signing silently.
- Only the DMG is uploaded for macOS (the fork updater reads the DMG; no zip target exists).
- Blocked before signing: the v0.1.7 run failed in macOS `Test frontend` (browserPasswords, island, updaterUI, systemPermissions, assistant), Windows `build:backend` (Telegram ldflags), and backend `go test`.
