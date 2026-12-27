# Claims

One line per file a lane edits outside its owned set: `lane | path | reason | date`.

lane-c | frontend/src/renderer/src/components/session/ToolCallContent.tsx | export HumanToolPreview (one keyword) so ToolDisclosure renders the body directly | 2026-12-27
lane-c | frontend/src/renderer/src/components/session/LiveEvent.tsx | pass verbose (useVerboseTranscript) and findActive to ToolDisclosure | 2026-12-27
lane-c | frontend/src/renderer/src/components/session/useVerboseTranscript.ts | new local stub of Lane B's useVerboseTranscript(); swap imports in ToolCalls.tsx and LiveEvent.tsx to composerKeys after merge | 2026-12-27
