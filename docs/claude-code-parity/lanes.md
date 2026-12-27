# Wave 9 lane briefs

Read first: `matrix.md`, `contract.md`, the approved plan at `~/.dicoding/acp/claude/plans/so-i-want-you-federated-avalanche.md`, and the fixtures in `backend/internal/acp/testdata/claude-parity/` (raw frames from the real adapter, the source of truth for shapes).

## Rules for every lane
- Work only in your worktree and branch (`di-wt-w9-<lane>`, `wave9/<lane>`, cut from `wave9/integration`). Commit there; never push, never touch main.
- Edit only the paths your lane owns. Need something outside it? Add a line to `claims.md` and stop on that item; carry on with the rest.
- Never edit shared files: anything in `protocol/`, generated `canonicalThreadTypes.ts`, migrations, route registration in `canonical_threads.go`, `acp-adapters.json`.
- Off-limits (another session's uncommitted work): `backend/internal/acp/{process,mcp_servers,manager,lifecycle,codex_config,turn_context}.go`.
- Simplest code that works (`/ponytail:ponytail`). Reuse existing helpers before writing new ones. No speculative options.
- Every behaviour you add gets one test that fails without it. Go: `go test ./internal/<pkg>/...`. Frontend: `bun test <file>` from `frontend/`.
- Done means: your package tests green, `go vet` / frontend typecheck clean for touched code, commit made. Report in `/caveman:caveman` style: files changed, test command + last lines of output, anything left in `claims.md`.

## Lane A: backend (Go)
Owns: new files `backend/internal/acp/{compaction,background_runtime,checkpoint,rewind,statusline,pure_mode}*.go` + tests; bodies in `backend/internal/server/claude_parity.go` + its test; new `backend/internal/storage/sqlite/claude_parity.go` queries. May claim `toolcontent.go` / `toolruntime.go`.
1. Translate `jetbrains.air.contextCompaction` on tool_call/tool_call_update into `ACPToolCall.Compaction`, and `jetbrains.air.asyncTasks.backgrounded` into `ACPToolCall.Runtime.Background`. Hook in where tool-call `_meta` (`commandTitle`, `terminal_info`) is already parsed, smallest change. Test by replaying `compact.jsonl` and `background-bash.jsonl`.
2. Checkpoints: shadow git per thread (`GIT_DIR=<jaz state dir>/checkpoints/<thread>.git`, `--work-tree=<thread cwd>`), snapshot when a user turn starts, honour `.gitignore`, skip when tracked size > 200 MB, prune to last 50, rows in `thread_checkpoints`. Expose one function for turn start; Opus wires the call site.
3. Rewind: `code` → restore files to the snapshot and delete files created after it; `conversation` → ACP `session/fork` with the adapter's `resumeSessionAt` (confirm the exact field from the adapter binary strings); `both` = both. Implement the three routes in `claude_parity.go`.
4. Pure mode: queries for `threads.pure_mode`; `pureModeLaunch(...) (skipPromptAppend, skipJaztools bool)` for the launcher. Opus wires it.
5. Status line: read `statusLine` from active Claude settings (`$CLAUDE_CONFIG_DIR/settings.json`, project `.claude/settings.json`, `.claude/settings.local.json`), run its command with Claude Code's JSON on stdin (session_id, cwd, model{id,display_name}, workspace{current_dir,project_dir}), 2 s timeout, throttle 300 ms, set `AgentSession.StatusLine`. `/superpowers:systematic-debugging` for fixture mismatches.

## Lane B: composer and keys (React)
Owns: `components/session/Composer.tsx`, `MentionInput.tsx`, new `composerKeys.ts` (+ test), new `RewindPicker.tsx`.
- Shift+Tab cycles the mode config option (default → acceptEdits → plan → back; bypassPermissions only when offered) with the existing setter; brief pill/toast.
- Esc while a turn runs → existing cancel. Esc-Esc within 600 ms on an empty composer → `RewindPicker` (user messages with checkpoints from `GET /v1/threads/{id}/checkpoints`; code+conversation / conversation / code → `POST /v1/threads/{id}/rewind`).
- `!cmd` at line start → send as a Bash request turn. `#note` → append to project CLAUDE.md via existing desktop file API, toast.
- Ctrl+O toggles `verboseTranscript` in existing session view state (lane C reads it).
- `/emil-design-eng` for feel. No transcript component edits.

## Lane C: transcript look (React)
Owns: `ToolCalls.tsx`, `toolPresentation.ts`, `ToolDisclosure.tsx`, `SystemEventRow.tsx`, `TokenStats.tsx`, new `ContextMeter.tsx`, `BackgroundTasksPanel.tsx`, `StatusLine.tsx` (+ tests).
- Tool rows like Claude Code desktop: verb + target, status dot, duration, one-line result, click to expand; `verboseTranscript` expands all.
- `compaction` → full-width boundary row "Conversation compacted · 32.9k → 19.1k tokens".
- `runtime.background` → "running in background" + listed in `BackgroundTasksPanel` (status, output tail).
- `ContextMeter` (percent of context window from usage), mode pill, `StatusLine` (renders `agent_session.status_line`, ANSI stripped).
- Restyle in place (`/redesign-existing-projects`, `/impeccable`, `/design-taste-frontend`). Mount points in `Transcript.tsx` / composer footer are Opus's: export components and say where they go.

## Lane D: Claude config managers (React)
Owns: new `components/claudeConfig/*` + tests.
- Panels for `/hooks`, `/permissions`, `/agents`, `/memory`, `/context`, `/cost` reading/writing the same files Claude Code uses (active `CLAUDE_CONFIG_DIR` + project `.claude/`) via existing desktop file APIs. `/mcp` → existing `MCPToolsModal`.
- Export `openClaudeConfigPanel(name)`; Opus wires slash interception. `/frontend-design` + `/impeccable`.

## Lane E: root-cause bug sweep
Owns: test files, plus files claimed one at a time in `claims.md` (never another lane's owned files).
- Evidence first: `go test ./... -count=3` in `backend`, `bun test` ×3 in `frontend`; adapter stderr side findings in `matrix.md`; known list: flaky `TestAnOutsiderWritingForAnotherBot…`, Ollama `/v1/responses` dropping the `developer` role, Build OS judge pinned to a purged headless shell.
- Per bug: reproduce → failing test → root fix → green ×3 (`/superpowers:systematic-debugging`). Deferred items get a written reason.
