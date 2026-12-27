package acp

// pureModeReader is the store query behind a thread's pure_mode flag.
type pureModeReader interface {
	ThreadPureMode(threadID string) (bool, error)
}

// pureModeLaunch says what a pure-mode thread skips at launch: the Jaz prompt
// append and the jaztools MCP server, so the agent runs as stock Claude Code.
// A failed read counts as off so a thread never fails to start over it.
func pureModeLaunch(store pureModeReader, threadID string) (skipPromptAppend, skipJaztools bool) {
	pure, err := store.ThreadPureMode(threadID)
	pure = pure && err == nil
	return pure, pure
}
