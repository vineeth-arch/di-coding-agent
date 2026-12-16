# Agent Handoff — Design Insaeit Agent

This implementation milestone is **complete and packaged**.

1. **Repository & Remotes**:
   - Local repo: `/Users/vineethnair/Vibe Code/di-coding-agent` (branch `main`, commits kept local; not pushed to `origin`).
   - `upstream`: `https://github.com/gluonfield/jaz.git` (`v0.0.323` / `bc26db013`).
2. **Packaged Artifacts**:
   - Mac app bundle: `frontend/dist/mac-arm64/Design Insaeit Agent.app` (`com.designinsaeit.dicoding`, ad-hoc local signed).
   - Installer DMG: `frontend/dist/Design Insaeit Agent-0.1.0-arm64.dmg`.
   - Mobile web bundle: `frontend/dist-web/`.
3. **Isolation Verified**:
   - Existing `/Applications/Jaz.app` and `~/Library/Application Support/Jaz` remain completely untouched.
   - Design Insaeit Agent runs on `127.0.0.1:5399` (`DICODING_ADDR`), `~/.dicoding` (`DICODING_HOME`), and `~/Library/Application Support/Design Insaeit Agent`.
4. **How to Continue / Extend**:
   - Run `./scripts/dev.sh` for hot development or `./scripts/build-macos.sh` to rebuild `Design Insaeit Agent.app` & `.dmg`.
   - Run `./scripts/upstream-sync.sh upstream/main` to review future upstream `gluonfield/jaz` updates.
