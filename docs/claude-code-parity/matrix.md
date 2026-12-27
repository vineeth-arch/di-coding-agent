# Claude Code parity matrix (confirmed 2026-12-27)

Evidence: live frames from claude-agent-acp 0.107.0-jaz.1 recorded by `scripts/record-claude-parity.ts` into `backend/internal/acp/testdata/claude-parity/`, plus code search on `origin/main` 60fbb11a1. Code graph: `graph/GRAPH_REPORT.md` (2458 nodes, AST only).

| Behaviour | Status | Evidence | Lane |
|---|---|---|---|
| Harness, preset prompt, tools | Have | adapter + bundled `claude`; `systemPromptMeta` appends | Gate |
| Slash commands | Have | `available_commands_update` in every fixture; `MentionInput.tsx:196` | Gate |
| Plan mode + ExitPlanMode approval | Have | `plan.requests.jsonl`: permission with allow_once / 3×allow_always / reject_once | Gate |
| Permission options incl. always-allow | Have | options rendered generically, `TranscriptPermissions.tsx:144` | Gate |
| Edit/Write/Bash tool calls + terminal output | Have | `edit-permission.jsonl` (terminal_info/output_delta/exit) | Gate |
| Subagents | Have | existing `testdata/claude-subagents` + `claude_subagents_test.go` | Gate |
| Compaction | **Gap** | adapter sends tool_call "Compact conversation" with `jetbrains.air.contextCompaction{trigger,preTokens,postTokens,durationMs}`; backend ignores it | A (translate) + C (row) |
| Background bash | **Gap** | `tool_call_update` with `jetbrains.air.asyncTasks.backgrounded=true`; backend ignores it | A (translate) + C (panel) |
| Context meter | Partial | `usage_update` with `_claude/model`; `TokenStats.tsx` | C |
| Shift+Tab, Esc, Esc-Esc, `!`, `#`, Ctrl+O | Missing | no handlers | B |
| Rewind (code + conversation) | Missing | adapter has `session/fork` + `resumeSessionAt`; backend unused | A |
| Status line | Missing | — | A + C |
| `/hooks` `/permissions` `/agents` `/memory` `/mcp` `/context` `/cost` GUIs | Missing | TUI-only | D |
| Pure Claude Code mode | Missing | append unconditional | A |

Side findings for lane E:
- Duplicate plugin name on every adapter start: "Plugin operations~g2@synced failed to load … declares the same plugin name "operations"". Config-level, logs an error each session.
- "Failed to read the skill files: Query closed before response received" when the adapter shuts down mid-skill-scan.
- internal/server flaked once on 2026-12-27 (FAIL after 256 s, then ok in 166 s). Find the flaky test with -count=5.
