# Design Insaeit Agent

A unified, local-first macOS Apple Silicon application built as a modular fork of [`gluonfield/jaz`](https://github.com/gluonfield/jaz) (`v0.0.323`), engineered for cross-provider coding continuity, live subscription quota tracking, safe automatic failover, universal skill/plugin management, isolated multi-agent workflows, and self-modification inside Developer Studio.

- **Application**: `Design Insaeit Agent.app` (`com.designinsaeit.dicoding`)
- **Isolated Data Root**: `~/.dicoding` (overrides: `DICODING_HOME`)
- **Isolated Loopback Backend**: `http://127.0.0.1:5399` (overrides: `DICODING_ADDR`)
- **macOS Keychain Service**: `com.designinsaeit.dicoding.master-key`

> Existing `/Applications/Jaz.app` (`~/.jaz`, port `5299`) remains completely untouched.

---

## Launch Instructions

### Run Packaged Application
Open:
```bash
open "frontend/dist/mac-arm64/Design Insaeit Agent.app"
```
Or install/update from the latest versioned DMG at `frontend/dist/Design Insaeit Agent-<version>-arm64.dmg`.
Every build via `./scripts/build-macos.sh` automatically increments the patch version (`0.1.0` → `0.1.1` → `0.1.2`…) while keeping the app name (`Design Insaeit Agent.app`), bundle ID (`com.designinsaeit.dicoding`), and data directories (`~/.dicoding`, `~/Library/Application Support/Design Insaeit Agent`) constant so macOS replaces the app in place without resetting settings or history.

### Run in Development Mode
```bash
./scripts/dev.sh
```

### Rebuild Locally
```bash
./scripts/bootstrap.sh
./scripts/build-macos.sh
```

---

## Upstream Update & Rollback Workflow

Automatic upstream updates are disabled (`electron-updater` and `jaz update` will never overwrite Design Insaeit Agent).

Check upstream changes (dry-run):
```bash
./scripts/upstream-sync.sh upstream/main
```

Create an isolated candidate branch, merge upstream, run tests, and build:
```bash
./scripts/upstream-sync.sh upstream/main --apply
```

Rollback to a prior state:
```bash
git checkout main
git branch -D upstream-sync-<timestamp>
```

---

## Configuration Backup & Restore

- Registry imports automatically snapshot `~/.dicoding/canonical` into `~/.dicoding/backups/registry/<backup_id>/` before writing.
- Rollback via UI (**Design Insaeit Agent Studio > Skills & MCP Registry > Rollback**) or API:
  `POST /v1/di/registry/backups/{id}/rollback`
- Full local state backup: archive `~/.dicoding/` and `~/Library/Application Support/Design Insaeit Agent/`.

---

## Mobile Remote Control (iPhone & Android)

1. Design Insaeit Agent preserves `jaz-ios` REST/SSE/push contracts on `127.0.0.1:5399` (localhost-bound by default).
2. A responsive mobile web build is produced at `frontend/dist-web/` (`bun run build:web`).
3. For phone/Android access over a trusted VPN (e.g. Tailscale), pass `--public-url` and `--allowed-origins` explicitly; never expose unauthenticated terminal access to the public internet.
4. Note: Mac-hosted execution requires the MacBook Air to remain awake and network-connected.

---

## Troubleshooting

- **Port `5399` already in use**: Set `DICODING_ADDR=127.0.0.1:5499` before launching `./scripts/dev.sh` or the backend binary.
- **Quota shows `Unknown`**: Ensure `codexbar` is installed and signed in for the target provider (`codexbar usage --format json --provider <name>`). Design Insaeit Agent never fabricates missing quota values.
- **Unsigned/Ad-hoc macOS Gatekeeper warning**: Local builds without an Apple Developer ID certificate are ad-hoc signed. Open via Finder right-click -> Open, or inspect `SECURITY.md` and code-signing notes in `TEST_REPORT.md`.

---

## Extending Design Insaeit Agent with Codex or Claude Code

1. Open **Developer Studio** inside the app (`/studio`) or create a new Git worktree:
   `git worktree add ../di-coding-feat -b feat/my-change`
2. Backend modules live in `backend/internal/{providershub,quota,failover,registry,devstudio}` with HTTP handlers in `backend/internal/httpapi/*` wired via `backend/internal/app/dicoding.go`.
3. Frontend Studio routes live in `frontend/src/renderer/src/routes/studio.tsx` and `frontend/src/renderer/src/lib/api/dicoding.ts`.
4. Verify before merging:
   - `cd backend && go test ./internal/providershub/... ./internal/quota/... ./internal/failover/... ./internal/registry/... ./internal/devstudio/... ./internal/app/...`
   - `cd frontend && bun run typecheck && bun run build:bundle`
