# Third-Party Notices — DI Coding (Design Insaeit Agent)

DI Coding is built upon open-source software. All original copyright notices and license terms are preserved.

## Foundation

- **Jaz (`gluonfield/jaz`)** — Apache License 2.0
  - Repository: https://github.com/gluonfield/jaz
  - Pinned Release / Commit: `v0.0.323` (`bc26db013c0c8eabc3af3cc4065b84fc29cc64a4`)
  - Integration: Direct source foundation fork (upstream remote retained).

## Referenced & Integrated Open-Source Projects

- **CodexBar (`steipete/CodexBar`)** — MIT License
  - Repository: https://github.com/steipete/CodexBar
  - Installed Version: `0.87.0` (via `steipete/tap/codexbar`)
  - Integration: Documented external CLI (`codexbar usage/cost/guard --json`).
- **harness-remote (`giuliastro/harness-remote`)** — Apache License 2.0
  - Repository: https://github.com/giuliastro/harness-remote
  - Integration: Architectural reference for session handoff state & permission boundaries.
- **CC-Switch (`farion1231/cc-switch`)** — MIT License
  - Repository: https://github.com/farion1231/cc-switch
  - Integration: Architectural reference for non-destructive config discovery & backup/rollback.
- **Rulesync (`dyoshikawa/rulesync`)** — MIT License
  - Repository: https://github.com/dyoshikawa/rulesync
  - Integration: Configuration format generation/conversion patterns for canonical skills & MCP definitions.
- **jaz-ios (`gluonfield/jaz-ios`)** — Apache License 2.0
  - Repository: https://github.com/gluonfield/jaz-ios
  - Integration: Backend HTTP/SSE/APNs wire compatibility.
- **jaz-tasks (`gluonfield/jaz-tasks`) & jaz-crm (`gluonfield/jaz-crm`)** — MIT License
  - Integration: Preserved Jaz built-in workspace capabilities.
