# Agent Handoff — Design Insaeit Agent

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
