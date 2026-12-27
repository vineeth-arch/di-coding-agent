# Claims

One line per file a lane edits outside its owned set: `lane | path | reason | date`.

B | frontend/src/renderer/src/components/session/ThreadView.tsx | mount: pass Composer new optional props modeOption (mode config option from derived.agentSession.config_options), onModeChange (config.mutate({id,value})), projectId, rewind={{threadId, messages (user messages id+text), onRewound}} | 2026-12-27
lane-c | frontend/src/renderer/src/components/session/ToolCallContent.tsx | export HumanToolPreview (one keyword) so ToolDisclosure renders the body directly | 2026-12-27
lane-c | frontend/src/renderer/src/components/session/LiveEvent.tsx | pass verbose (useVerboseTranscript) and findActive to ToolDisclosure | 2026-12-27
lane-c | frontend/src/renderer/src/components/session/useVerboseTranscript.ts | new local stub of Lane B's useVerboseTranscript(); swap imports in ToolCalls.tsx and LiveEvent.tsx to composerKeys after merge | 2026-12-27
A | backend/internal/acp/toolcontent.go, toolruntime.go | compaction + background meta parsing (task 1) | 2026-12-27
A | backend/internal/storage/claude_parity.go (new, type only) | ThreadCheckpoint shared by acp, server, sqlite without import cycle | 2026-12-27
A | backend/internal/acp/{job,session_controls,prompt_delivery,usage,turns}.go | one-line statusLine refresh hooks (+ jobState.statusLine field) | 2026-12-27
E | backend/internal/bots/rooms.go | track in-flight group deliveries so tests (and shutdown) can drain them deterministically; fixes flaky TestAnOutsiderWritingForAnotherBot | 2026-12-27
E | backend/internal/bots/service.go | add deliveries WaitGroup field | 2026-12-27
