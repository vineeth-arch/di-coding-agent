// Stand-in for Lane B's `useVerboseTranscript()` (composerKeys.ts, branch
// wave9/lane-b). Same name and signature so merging is a one-line import swap
// in ToolCalls.tsx and LiveEvent.tsx.
export function useVerboseTranscript(): boolean {
  return false
}
