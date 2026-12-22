# Agent Handoff — Design Insaeit Agent

## 2026-12-22 — Plan approval repair candidate

- Worktree: `/Users/vineethnair/Vibe Code/di-coding-agent-plan-approval`, branch `fix/plan-approval-review`, based on `14233b0c6`.
- Fixed missing session ID in Antigravity proposal events (delivery and persistence), included full plan documents, retained approval UI for mode switches without inline raw-input plan text, and removed the native blanket permission-bypass flag.
- Regression coverage exercises real ACP permission handling and turn completion, event delivery, persisted plan text, stale-artifact exclusion, and explicit denial.
- Native Antigravity 1.5.14 accepted initialize, session creation, and Plan mode without the bypass flag. No AI prompt was sent.
- v0.1.11 candidate is separate from ongoing edits in `di-coding-agent`; do not overwrite or bundle those edits accidentally.
- Verification: focused ACP regressions passed normally and with `-race`; `go vet ./internal/acp` passed. Desktop/web builds completed. The initial local signature was invalid; re-signed the candidate ad hoc with preserved identifiers/entitlements and regenerated the DMG. DMG checksum and deep/strict signature of the app mounted from that DMG both passed. The reusable build script's signing path still needs separate investigation.
- Full server suite passed. Full ACP suite failed in `TestProcessEnvUsesHostHomeForClaude`, `TestProbeReadinessRequiresClaudeExecutable`, and `TestApprovedPlanClearsTurnPlanIntent/plan`. The first two were already recorded as baseline failures; the third was reproduced against the original checkout with no ACP diff. It conflicts with the newer explicit-denial-clears-intent tests and was left outside this repair.
- Source/build commit: `3ac4b6db4`; installer: `frontend/dist/Design Insaeit Agent-0.1.11-arm64.dmg`. Dependencies were reused through a temporary node_modules symlink, removed after packaging.
- Installation, restart, GitHub push/release and live authenticated plan execution remain pending. Earlier approvals were explicitly invalidated.

This implementation milestone is **complete and packaged**.

1. **Repository & Remotes**:
   - Local repo: `di-coding-agent (repo root)` (branch `main`, commits kept local; not pushed to `origin`).
   - `upstream`: `https://github.com/gluonfield/jaz.git` (`v0.0.323` / `bc26db013`).
2. **Packaged Artifacts**:
   - Mac app bundle: `frontend/dist/mac-arm64/Design Insaeit Agent.app` (`v0.1.2`, `com.designinsaeit.dicoding`, ad-hoc local signed).
   - Installer DMG: `frontend/dist/Design Insaeit Agent-0.1.2-arm64.dmg`.
   - Mobile web bundle: `frontend/dist-web/`.
3. **Isolation Verified**:
   - Existing `/Applications/Jaz.app` and `~/Library/Application Support/Jaz` remain completely untouched.
   - Design Insaeit Agent runs on `127.0.0.1:5399` (`DICODING_ADDR`), `~/.dicoding` (`DICODING_HOME`), and `~/Library/Application Support/Design Insaeit Agent`.
4. **How to Continue / Extend**:
   - Run `./scripts/dev.sh` for hot development or `./scripts/build-macos.sh` to rebuild `Design Insaeit Agent.app` & `.dmg`.
   - Run `./scripts/upstream-sync.sh upstream/main` to review future upstream `gluonfield/jaz` updates.

## 2026-12-16 — iPhone PWA over Tailscale
- `frontend/vite.web.config.ts` proxy now targets 127.0.0.1:5399 (was 5299).
- `scripts/mobile.sh`: builds `dist-web`, runs `vite preview` on 127.0.0.1:4173, exposes via `tailscale serve` HTTPS. Verified page + proxied `/health` 200 locally. Live at the tailnet HTTPS URL; `preview.allowedHosts` permits `.ts.net` (Vite otherwise 403s).

## 2026-12-16 — Local GitHub repos, live model switching, Finder picker
- Repos list/clone needs `gh auth login`; nothing else. Routes in `backend/internal/httpapi/github`.
- Model/agent switch: `backend/internal/server/agent_model.go`; auto-failover hook `backend/internal/app/failover_hook.go`. Paid APIs still never auto-selected.
- Not click-tested in UI yet: header model picker cross-agent switch, Finder picker, repo clone.

## 2026-12-19 — "Reconnecting to backend…" never recovered
- Cause: if the local backend process died mid-session (crash, killed port holder), nothing restarted it; the renderer poll showed "Reconnecting…" / "Couldn't load agents" forever.
- Fix: `frontend/src/renderer/src/lib/connection.ts` `schedulePoll` calls `startLocalBackend()` after the second consecutive missed poll on the local URL (idempotent: adopts a healthy backend, else respawns; `auth.json` key is stable so the token stays valid). Test in `connection.test.mjs`.
- Root cause of the original death is unknown; `main.log` in the app's logs dir has `local backend child exit ... detail=` lines.
